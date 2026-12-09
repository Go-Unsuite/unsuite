# Examples

Each page is one run: the file unsuite read, the command, the output, and the file it wrote.

| Page | Read it when |
| --- | --- |
| [SetupTest and TearDownTest](setup-test.md) | The suite builds its state in `SetupTest` and clears it in `TearDownTest`. |
| [SetupSuite and TearDownSuite](setup-suite.md) | Setup should run once for the package, or it uses `t.TempDir` and cannot. |
| [s.Run and subtest hooks](subtests.md) | A suite method calls `s.Run`, `SetupSubTest`, or `TearDownSubTest`, or the test calls `SetupTest` itself. |
| [A base suite several suites embed](base-suite.md) | More than one suite embeds the same base. |
| [Assertions as plain checks](stdlib-assertions.md) | You pass `--assert=stdlib`, including calls that stay testify. |
| [Parallelizing ordinary tests](parallelize.md) | You want `t.Parallel()` on tests that are already functions. |
| [Subtests on an ordinary test](ordinary-subtests.md) | A direct `t.Run` must stay sequential: a parent `defer`, a shared variable, the parent's `t`, or `os.Setenv` in the child. |
| [Suites and tests the rules leave alone](unchanged.md) | A test stays sequential (P001, P013), or a suite must stay a suite (P004, R001). |
| [Verify](verify.md) | `--verify` rejects a package, or a test fails only after it is made parallel. |
| [JSON for CI and agents](json.md) | A script or an agent reads `analyze --json` or `migrate --json`. |
| [Names the rewrite produces](names.md) | You need the generated file, fixture, constructor, or test name, including a collision. |
