# unsuite

[unsuite.dev](https://unsuite.dev)

unsuite rewrites [testify](https://github.com/stretchr/testify) suite tests into plain Go tests. testify runs every suite method on one shared struct, so those tests cannot use `t.Parallel()`. unsuite gives each test its own fixture, keeps the setup and helpers you wrote, and adds `t.Parallel()` only where the safety rules allow it.

`analyze` reports which suites can convert and which tests must stay sequential, including checks from flakylint and testifylint. `migrate` prints a diff, or writes it. It can also parallelize ordinary tests and turn assertions into `if` checks. Output is text or stable JSON.

## Install

```sh
go install github.com/mchau/unsuite/cmd/unsuite@latest
```

From a clone of this repository:

```sh
go build -o unsuite ./cmd/unsuite
```

unsuite has to be built with a Go at least as new as the module it reads. The binary type-checks that module with the standard library it was compiled with. This repository builds with Go 1.26.

If the `go` command rejects the module's `go` line, unsuite exits 2. With `GOTOOLCHAIN=local` and a `go.mod` that says `go 1.99`, `unsuite analyze` printed:

```text
load packages: err: exit status 1: stderr: go: go.mod requires go >= 1.99 (running go 1.26.1; GOTOOLCHAIN=local)
```

`1.99` was written into that `go.mod` to force the failure. unsuite also stops when `go env GOVERSION` is newer than the Go that compiled the binary. That error names both versions and tells you to rebuild. See [docs/how-to.md](docs/how-to.md).

## Quick start

Flags go before package patterns. The default pattern is `./...`. Nothing is written unless you pass `--write`.

```sh
unsuite analyze --summary ./...
unsuite migrate ./...
unsuite migrate --write --verify ./...
```

`--verify` runs `go vet` and `go test -race -shuffle=on` on an overlay first. Packages that fail are left unchanged.

A suite like this:

```go
type RewardsSuite struct {
	suite.Suite
	svc *service
}

func (s *RewardsSuite) SetupTest() { s.svc = &service{} }

func (s *RewardsSuite) TestGrantsReward() {
	reward, err := s.svc.Grant()
	s.NoError(err)
	s.Equal(7, reward)
}

func TestRewards(t *testing.T) { suite.Run(t, new(RewardsSuite)) }
```

becomes `TestRewards_GrantsReward`, with `t.Parallel()` and a `rewardsFixture` built inside the test. The full file, and the cases that do not convert, are in [docs/tutorial.md](docs/tutorial.md).

## Documentation

The index is [docs/README.md](docs/README.md). A complete conversion is in [docs/tutorial.md](docs/tutorial.md). The cart suite, with its analyze report, is in [docs/examples/setup-test.md](docs/examples/setup-test.md).

| Doc | What it is for |
| --- | --- |
| [Documentation index](docs/README.md) | Every user page |
| [Tutorial](docs/tutorial.md) | One suite, from `suite.Run` to a fixture, in four steps |
| [How-to](docs/how-to.md) | Analyze, migrate with `--verify`, trust a package, run under `go vet` |
| [CLI reference](docs/cli.md) | Flags, `.unsuite.yaml`, exit status, rules, JSON fields |
| [Why it works this way](docs/explanation.md) | The pipeline, the fixture copy, and what the rewrite refuses to invent |
| [Examples](docs/examples/README.md) | One line per worked scenario: when to read it |
| [FAQ](docs/faq.md) | Skipped packages, toolchain mismatch, mocks, exit code 1 |
| [Plan schema](docs/plan-schema.md) | The JSON `migrate` builds before it edits |
| [Analysis schema](docs/rules/schema.md) | The JSON `analyze --json` prints |
| [Compact report schema](docs/summary-schema.md) | Grouped findings and explicit outcomes for agents |
| [Agent snippet](docs/agents.md) | A section to paste into a repository's `AGENTS.md` |

## Commands

| Command | What it does |
| --- | --- |
| `unsuite analyze [packages]` | Print suites, tests, and findings. Does not edit files |
| `unsuite migrate [packages]` | Print a unified diff. Does not edit files |
| `unsuite migrate --write --verify [packages]` | Write packages that pass `go vet` and `go test -race` |
| `unsuite migrate --parallelize` | Also add `t.Parallel()` to safe ordinary tests |
| `unsuite migrate --assert=stdlib` | Also rewrite testify assertions that have an exact Go form |
| `go test ./...` | Run this repository's tests |

Exit status is 0 when the report is clean, 1 when it asks you to look (a blocker, an unchanged suite, a skipped package, a flaky test, or an assertion left as testify), and 2 when the command itself failed. A `report` finding does not by itself fail `analyze`. It does stop conversion, so `migrate` exits 1. Details are in [docs/cli.md](docs/cli.md).

## Contributing

[AGENTS.md](AGENTS.md) is the contributor guide: the pipeline, how to add a rule, and how the tests are laid out.

## License

There is no license file in this repository yet. Until one is added, the usual copyright terms apply and reuse is not granted.
