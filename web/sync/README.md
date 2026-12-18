# Shared client sync module

`sync.ts` is the one module every browser application uses to talk to the server (design §2.8). It
implements [docs/protocol.md](../../docs/protocol.md): hello and identity, subscriptions with gap repair,
commands kept on the device until acknowledged and resent in order with the same identifiers, the clock
estimate, heartbeats with health figures, the connection indicator, the notice area, and wake handling.

It is bundled into every application by `web/build.mjs` (see [web/README.md](../README.md) for the
tooling). The protocol semantics are tested on the server side with simulated Go clients
(`internal/gateway`); the browser build is exercised by the Playwright scenarios in `web/e2e`. The clock
estimator alone is tested without a browser, in `web/e2e/clock.spec.ts`, as the Go reference is in
`internal/clock`. What it does when heartbeats go unanswered is tried in `web/e2e/heartbeat.spec.ts`,
which stands in a page's connection to lose the answers.
