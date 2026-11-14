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

## Analysis and go vet

Analyze includes the upstream flakylint and testifylint analyzers. Findings use
`tool/check` rule ids and link to the source tool. All enabled flakylint checks
(eventuallyeffect, exitfatal, hardport, httptestclose, maporder, parallelglobal,
and sleepassert) have `blocks-parallel` severity and cause exit status 1.
Testifylint checks, including expected-actual, are warnings and do not change
parallel or conversion eligibility.

P012 detects shared package-variable writes even before a test calls
`t.Parallel()`, including writes through helpers. A matching upstream
parallelglobal finding at the same position is reported once as P012.
P003 and P005 remain retired.

The exported `analyzer.Analyzer` is a standard Go analysis pass for all active
own rules: P001, P002, P004, and P006 through P012. It can be used by
golangci-lint integrations. The separate unsuitevet program runs it under vet:

```sh
go build -o /tmp/unsuitevet ./cmd/unsuite-vet
go vet -vettool=/tmp/unsuitevet ./...
```

Imported-helper diagnostics use a valid caller location in the analysis pass
and retain the helper's source location in the diagnostic message.
