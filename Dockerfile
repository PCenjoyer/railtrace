FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ENV CGO_ENABLED=0
RUN go build -trimpath -o /out/railtraced ./cmd/railtraced && \
    go build -trimpath -o /out/railctl ./cmd/railctl

FROM build AS test
CMD ["go","test","-count=1","-timeout=120s","-v","./internal/pglog","./internal/stream"]

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/ /
USER 65532:65532
EXPOSE 8080 9090
ENTRYPOINT ["/railtraced"]
