# Known Flaky Tests

Some checks fail once and pass on a re-run. This page lists them.

A cause marked VERIFIED was reproduced on a test host. A cause marked UNVERIFIED is the best current idea and may be wrong.

## Re-run one test

```sh
go test . -run '^TestFramerXlStorageDoesNotAllocate$' -count=100
```

`-count=100` repeats the test 100 times so an intermittent failure has more chances to appear. Add `-race` to check for data races or `-cpu=1,2,8` to run with different values of `GOMAXPROCS`. On Linux, `taskset -c 0 go test ...` restricts the run to CPU 0.

## The list

| Test | What you see | Cause | Status | Run from the repository root |
| --- | --- | --- | --- | --- |
| `TestFramerXlStorageDoesNotAllocate` in the root package | `3145732 framed bytes: allocations=1 want=0` appeared once in CI. | VERIFIED. `testing.AllocsPerRun` counts every allocation in the process, including work left running by other tests. The full package reproduced one failure in 400 measurements. The isolated test passed all 400 measurements. | Fixed in `ab45c0fbb`. The test now measures allocations in a fresh process. A real allocation in the framer still fails the check. | `go test . -run '^TestFramerXlStorageDoesNotAllocate$' -count=100` |
| `TestApplyPprofModeOnOffAndMove` in `provider` | Reported to fail on a WSL host and pass on CI | UNVERIFIED. The test opens real loopback listeners, including the default `127.0.0.1:6060`, so another process on the host can affect it. Run alone 20 times on a WSL host, it passed every time. | Open. | `go test ./provider -run '^TestApplyPprofModeOnOffAndMove$' -count=20` |
