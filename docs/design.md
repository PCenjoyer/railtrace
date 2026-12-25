# Railtrace · design notes

A payment can have three different histories. The processor describes what happened.
A bank statement describes cash movement. The operator sees both streams in delivery
order, often with retries and delays. Railtrace keeps these histories distinct.

## Decisions

1. **Keep the evidence.** One append records an entire import. Preserve duplicate
   deliveries and conflicting payloads so an operator can see why they did or did
   not affect money.
2. **Project at a revision.** Limit input by arrival order, then run the business
   rules in event time. Late evidence may change the present interpretation.
   Prior revisions remain reproducible.
3. **Compare gross settlement less refunds with signed bank lines.** Reconcile
   by payment and currency. Show absolute discrepancies so a short deposit cannot
   be hidden by an unrelated overpayment.
4. **Preview first.** A dry run uses the same projector as a write. Editing another
   operator's revision must fail explicitly.
5. **Bound the experiment.** A single local writer and bounded in-memory replay
   make every decision inspectable. No live banking credentials or money movement.

All inputs use integer minor units. The supported currencies have two decimal places.
The model assumes immediate cash impact for refunds and ignores fees, FX, reserves,
chargebacks and settlement calendars. A discrepancy means "investigate" and does
not establish that money was lost.
