package stream

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"

	"railtrace/internal/lab"
)

const (
	cacheTimeout = 500 * time.Millisecond
	cacheTTL     = 10 * time.Minute
)

func cacheKey(hash string) string { return "railtrace:view:v1:" + hash }

// The checksum detects accidental damage to a cached projection. Redis must
// be trusted: the checksum does not authenticate a writer.
type cachedView struct {
	Checksum string          `json:"checksum"`
	View     json.RawMessage `json:"view"`
}

func checksum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func decode(data []byte, rev int, hash string) (lab.View, error) {
	var envelope cachedView
	var v lab.View
	if json.Unmarshal(data, &envelope) != nil || envelope.Checksum != checksum(envelope.View) ||
		json.Unmarshal(envelope.View, &v) != nil || !matches(v, rev, hash) {
		return lab.View{}, errors.New("invalid cached projection")
	}
	return v, nil
}

func matches(v lab.View, rev int, hash string) bool {
	if rev <= 0 || v.Preview || v.Revision != rev || len(v.History) != rev ||
		v.History[rev-1].Hash != hash || len(v.Ledger.Decisions) != len(v.Events) ||
		len(v.Recon.Decisions) != len(v.Lines) {
		return false
	}
	var events, lines int
	for i, r := range v.History {
		if r.Seq != i+1 || r.Events < 0 || r.Lines < 0 || r.Events+r.Lines <= 0 {
			return false
		}
		events += r.Events
		lines += r.Lines
	}
	return len(v.Events) == events && len(v.Lines) == lines
}

func (p *Pipeline) save(ctx context.Context, hash string, v lab.View) error {
	if v.Revision < p.Head() {
		return nil // Became historical during replay.
	}
	if !matches(v, v.Revision, hash) {
		return errors.New("projection does not match journal head")
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(cachedView{Checksum: checksum(raw), View: raw})
	if err != nil {
		return err
	}
	if hash != p.HeadHash() {
		return nil // Newer head while encoding, no warming needed.
	}
	write, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	return p.cache.Set(write, cacheKey(hash), payload, cacheTTL).Err()
}

// View only caches committed heads. Historical replays include today's full
// history, and previews contain private inputs. Neither can reuse an old key.
func (p *Pipeline) View(rev int, extra *lab.Batch) (lab.View, error) {
	if extra != nil || rev <= 0 || rev != p.Head() {
		return p.Store.View(rev, extra)
	}
	hash := p.HeadHash()
	if rev != p.Head() || hash == "" {
		return p.Store.View(rev, nil)
	}
	ctx, cancel := context.WithTimeout(context.Background(), cacheTimeout)
	data, err := p.cache.Get(ctx, cacheKey(hash)).Bytes()
	cancel()
	if err == nil {
		cached, decodeErr := decode(data, rev, hash)
		if decodeErr == nil && hash == p.HeadHash() {
			p.hits.Add(1)
			return cached, nil
		}
		if decodeErr != nil {
			p.failures.Add(1)
		}
	}
	p.misses.Add(1)
	if err != nil && !errors.Is(err, redis.Nil) {
		p.failures.Add(1)
		return p.Store.View(rev, nil) // Avoid a second timeout on a failed connection.
	}
	v, err := p.Store.View(rev, nil)
	if err != nil {
		return lab.View{}, err
	}
	if err := p.save(context.Background(), hash, v); err != nil {
		p.failures.Add(1)
	}
	if len(v.History) != p.Head() {
		return p.Store.View(rev, nil) // An append raced the cache fill.
	}
	return v, nil
}
