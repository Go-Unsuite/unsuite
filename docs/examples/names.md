# Names the rewrite produces

The stem drops a final `Suite`, then a final `Test`. The fixture's first letter is lower. A leading acronym follows Go's usual spelling in the fixture type and the file name. Constructor names keep the acronym's capitals. These fixture and constructor names are reserved by the plan, but omitted from the output when a suite needs neither.

Each suite below has one method, `TestGrantsReward` or `TestGet`, and one assertion. They lived in separate packages of one module so the generated names would not collide. The command was `unsuite migrate --json --write --verify ./...`. Exit status 1, because the clash package below stayed unchanged. Stderr was empty. `assertions` was `[]`.

| Suite | File unsuite wrote | Reserved fixture | Reserved constructor | Test |
| --- | --- | --- | --- | --- |
| `RewardsSuite` | `rewards/rewards_test.go`, rewritten in place | `rewardsFixture` | `newRewardsFixture` | `TestRewards_GrantsReward` |
| `ProviderRepositoryTestSuite` | `repo/provider_repository_test.go`. `repo/repo_test.go` was deleted | `providerRepositoryFixture` | `newProviderRepositoryFixture` | `TestProviderRepository_GrantsReward` |
| `rewardsSuite` | `lower/rewards_test.go`. `lower/lower_test.go` was deleted | `rewardsFixture` | `newRewardsFixture` | `TestRewards_GrantsReward` |
| `HTTPClientSuite` | `httpclient/http_client_test.go`. `httpclient/client_test.go` was deleted | `httpClientFixture` | `newHTTPClientFixture` | `TestHTTPClient_Get` |

These suites contain only assertions, so their generated files contain plain test functions without fixtures or constructors. `HTTPClientSuite` is the acronym case. Its test starts:

```go
func TestHTTPClient_Get(t *testing.T) {
```

## A collision leaves both suites unchanged

`clash/clash_test.go` declares `RewardsSuite` and `rewardsSuite` in one package. Both want `rewards_test.go`, `rewardsFixture`, and `TestRewards_GrantsReward`.

```sh
unsuite migrate ./clash
```

Exit status 1. Stdout was empty. Stderr:

```text
unchanged suite RewardsSuite (clash/clash_test.go:9:6)
  collision: Generated file, fixture or test name collision with another suite or existing declaration in the directory.
unchanged suite rewardsSuite (clash/clash_test.go:15:6)
  collision: Generated file, fixture or test name collision with another suite or existing declaration in the directory.
```

The file was not modified. An internal test package and the matching external test package share that directory, so a generated name can collide across them too. [plan-schema.md](../plan-schema.md) states that reservation. The run above is two suites in one package.
