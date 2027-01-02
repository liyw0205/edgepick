# Optimizer benchmarks

The optimizer benchmarks use deterministic synthetic candidates and the public
`optimizer.Run` and `optimizer.Rank` APIs. They do not make network requests:
`Run` receives an in-process probe function that returns fixed measurements.
Candidate addresses are generated from the reserved benchmarking range
`198.18.0.0/15`.

Run from the repository root:

```sh
GOMAXPROCS=2 go test ./internal/optimizer -run '^$' -bench 'BenchmarkRunSyntheticCandidates' -benchmem
```

The suite has `candidates_1000`, `candidates_5000`, and `candidates_10000`
sub-benchmarks for both `Run` and `Rank`. `Run` uses two workers and measures
per-call wall time and Go allocation statistics while executing all candidate
work and sorting its results. `Rank` measures ranking and its result-copying,
deduplication, and quota processing; its synthetic input is prepared before
timing starts. Go's benchmark output reports `ns/op`, `B/op`, and `allocs/op`.

These are local CPU/allocation simulations, not probe-performance estimates.
They do not model DNS, TCP/TLS/HTTP behavior, remote latency, response variance,
network failures, cancellation, or download/WS verification. Worker scheduling,
hardware, Go version, and benchmark calibration affect measurements. Run the
command in the target environment when collecting measurements; no measured
results are asserted here.
