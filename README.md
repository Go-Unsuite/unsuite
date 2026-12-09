# unsuite

unsuite rewrites [testify](https://github.com/stretchr/testify) suite tests into plain Go tests. testify runs every suite method on one shared struct, so those tests cannot use `t.Parallel()`. unsuite gives each test its own fixture, keeps the setup and helpers you wrote, and adds `t.Parallel()` only where the safety rules allow it.

`analyze` reports which suites can convert and which tests must stay sequential, including checks from flakylint and testifylint. `migrate` prints a diff, or writes it. It can also parallelize ordinary tests and turn assertions into `if` checks. Output is text or stable JSON.

## Install

```sh
go install github.com/mchau/unsuite/cmd/unsuite@latest
```

The `go` command must be at least as new as the language version of the module you point it at. This repository builds with Go 1.26.

## Quick start

Flags go before package patterns. The default pattern is `./...`. Nothing is written unless you pass `--write`.

```sh
unsuite analyze ./...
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

| Doc | What it is for |
| --- | --- |
| [Tutorial](docs/tutorial.md) | One suite, from `suite.Run` to a fixture, in four steps |
| [Examples](docs/examples.md) | Setup once, embedded base suites, subtests, stdlib assertions, names |
| [How-to](docs/how-to.md) | Analyze, migrate with `--verify`, trust a package, run under `go vet` |
| [CLI reference](docs/cli.md) | Flags, `.unsuite.yaml`, exit status, rules, JSON fields |
| [Why it works this way](docs/explanation.md) | The pipeline, the fixture copy, and what the rewrite refuses to invent |
| [Plan schema](docs/plan-schema.md) | The JSON `migrate` builds before it edits |
| [Analysis schema](docs/rules/schema.md) | The JSON `analyze --json` prints |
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
