# unsuite

unsuite is an open\-source Go command\-line tool that rewrites testify suite tests into plain Go tests. Each test gets its own fixture, and the tool adds t.Parallel\(\) only where analysis finds nothing unsafe. The analyze command reports each suite&\#39;s convertibility and each test&\#39;s parallel\-safety blockers, including flakylint and testifylint checks. The migrate command shows a dry\-run diff or writes the changes. It can also parallelize ordinary tests and convert assertions to the standard library. Output is text or stable JSON so agents can drive it.

## Run

```sh
go run ./cmd/app
```

## Test

```sh
go test ./...
```
