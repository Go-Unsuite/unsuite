# JSON for CI and agents

`--json` prints one document on stdout and does not mix notes into it. The tool writes a single line. The documents below are pretty-printed. `schema` is `1`. A breaking change increments it.

Use `--json` from CI and from an agent. Every finding has a file position, a rule, a reason, and a suggested fix. The loop to paste into a repository's `AGENTS.md` is in [agents.md](../agents.md).

## analyze

On the cart suite from [setup-test.md](setup-test.md):

```sh
unsuite analyze --json .
```

Exit status 0. The document:

```json
{
  "schema": 1,
  "findings": [],
  "suites": [
    {
      "name": "CartSuite",
      "package": "example.com/cart",
      "position": "cart_test.go:33:6",
      "entry_points": [
        {
          "name": "TestCart",
          "package": "example.com/cart",
          "position": "cart_test.go:57:1",
          "subtests": null
        }
      ],
      "fields": [
        {
          "name": "Suite",
          "type": "suite.Suite",
          "position": "cart_test.go:34:8"
        },
        {
          "name": "cart",
          "type": "*cart.cart",
          "position": "cart_test.go:35:2"
        }
      ],
      "hooks": [
        {
          "name": "SetupTest",
          "position": "cart_test.go:39:1",
          "reads": null,
          "writes": [
            "cart"
          ],
          "calls": null
        },
        {
          "name": "TearDownTest",
          "position": "cart_test.go:44:1",
          "reads": [
            "cart"
          ],
          "writes": null,
          "calls": null
        }
      ],
      "helpers": null,
      "convertible": true,
      "tests": [
        {
          "name": "TestAddItem",
          "position": "cart_test.go:48:1",
          "reads": [
            "cart"
          ],
          "writes": null,
          "calls": null,
          "can_run_in_parallel": true
        },
        {
          "name": "TestStartsEmpty",
          "position": "cart_test.go:53:1",
          "reads": [
            "cart"
          ],
          "writes": null,
          "calls": null,
          "can_run_in_parallel": true
        }
      ]
    }
  ],
  "tests": []
}
```

`findings` is empty, so this `analyze` exits 0. `convertible` and `can_run_in_parallel` are the fields to branch on. A `report` or a P007 warning can leave the status at 0 while still keeping a suite or a test out of the parallel rewrite. Empty discovery collections may be `null`. Top-level arrays are arrays. The field list is [rules/schema.md](../rules/schema.md).

A package that does not load is a top-level `skipped` entry, and the status is 1. Text mode also prints it on stderr. See [faq.md](../faq.md).

## migrate

```sh
unsuite migrate --json .
```

Exit status 0. The document has `schema`, `settings`, `plan`, `diagnostics`, `verification`, `flaky`, `changes`, `assertions`, and `outcome`. The excerpt below predates the additive `outcome` and telemetry settings fields; see the [CLI reference](../cli.md) for those fields. `skipped` is omitted when nothing was skipped. These fields are the ones a script checks first, pretty-printed from that run. `plan` and `changes` are omitted here.

```json
{
  "schema": 1,
  "settings": {
    "command": "migrate",
    "dry-run": true,
    "write": false,
    "json": true,
    "verify": false,
    "count": 1,
    "trust": [],
    "suite": "",
    "parallelize": false,
    "assert": "testify",
    "style": "fixture"
  },
  "diagnostics": [],
  "verification": [],
  "flaky": [],
  "assertions": []
}
```

`settings` is the flags and config that were actually used, including defaults. `plan.files[0]` in this run converts `CartSuite` in place (`rewrite_original` true, `new_file` `cart_test.go`) to fixture `cartFixture` and constructor `newCartFixture`. Both tests are `parallel` true, named `TestCart_AddItem` and `TestCart_StartsEmpty`. `SetupTest` targets `fixture_constructor`. `TearDownTest` targets `t.Cleanup`. `changes` has one object: `path` `cart_test.go`, `created` false, and `diff`, the same unified diff the text command prints. The plan shape is [plan-schema.md](../plan-schema.md).

An empty `assertions` list is `[]` with or without `--verify`. The document above is a dry run, so `verify` is false. `unsuite migrate --json --verify .` on the same cart suite also printed `"assertions": []`.

## A suite left unchanged

`migrate --json` on the pointer-embed suite from [unchanged.md](unchanged.md) exits 1. `diagnostics` is the reason. Pretty-printed from that run:

```json
[
  {
    "package": "example.com/cases/embed",
    "suite": "Base",
    "position": "embed/user_test.go:9:6",
    "reasons": [
      {
        "code": "rewrite",
        "message": "Base is used outside its methods in embed/user_test.go; move that use into a test or helper method first"
      }
    ]
  },
  {
    "package": "example.com/cases/embed",
    "suite": "UserSuite",
    "position": "embed/user_test.go:12:6",
    "reasons": [
      {
        "code": "R001",
        "message": "Embedded custom base suite is left unchanged: only a base suite declared in this package, embedded by value and itself embedding suite.Suite, converts.",
        "finding": {
          "rule_id": "R001",
          "severity": "report",
          "suite": "UserSuite",
          "test": "",
          "position": "embed/user_test.go:12:25",
          "reason": "Embedded custom base suite is left unchanged: only a base suite declared in this package, embedded by value and itself embedding suite.Suite, converts.",
          "suggested_fix": "Embed the base by value from this package, or replace it with a direct suite.Suite embedding and move its fields and methods onto this suite.",
          "rule_url": "docs/rules/R001.md"
        }
      }
    ]
  }
]
```

`reasons[].code` is a report rule id, `collision`, `base`, `analysis`, or `rewrite`. When the reason comes from analysis, `finding` is the original finding, including `suggested_fix` and `rule_url`. Apply `suggested_fix` at `position`, then run `analyze --json` again.

## What else lands in the document

| Field | When it is non-empty | Example |
| --- | --- | --- |
| `verification` | `--verify` rejected a package. `step` is `vet` or `test`. `already_failing` is true when the original package fails that step too. `changes` does not include that package | [verify.md](verify.md) |
| `flaky` | A test failed only after this run made it parallel. It was written sequential. `seed` is the `-test.shuffle` seed | [verify.md](verify.md) |
| `assertions` | `--assert=stdlib` left a call as testify. Each entry has `position`, `assertion`, and `reason` | [stdlib-assertions.md](stdlib-assertions.md) |
| `skipped` | A matched package did not load. Omitted when empty | [faq.md](../faq.md) |

Exit status is still 1 when any of those is non-empty, or when analysis has an `error` or `blocks-parallel` finding. The JSON is on stdout either way. Exit 2 prints an error document on stdout with `format: "error"`, `code`, `message`, and any paths already `written`. The message is also on stderr.

Use `--json --summary` for grouped findings, explicit effects, and concise outcomes; the shape is in [summary-schema.md](../summary-schema.md).
