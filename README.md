# spooky-gherkin

An [MCP](https://modelcontextprotocol.io/specification/2026-07-28) server of
Gherkin tools, built on Cucumber's own Go parser. It parses, compiles,
validates and extracts [Gherkin](https://cucumber.io/docs/gherkin/), in
classic `.feature` syntax, in
[Markdown with Gherkin](https://github.com/cucumber/gherkin/blob/main/MARKDOWN_WITH_GHERKIN.md),
and in ```` ```gherkin ```` code blocks inside any Markdown document.

## Versions

| | Version |
|---|---|
| Gherkin | **v43.1.1**: [`github.com/cucumber/gherkin/go/v43`](https://pkg.go.dev/github.com/cucumber/gherkin/go/v43) |
| Cucumber messages | v35.0.0 (`github.com/cucumber/messages/go/v35`) |
| Cucumber tag expressions | v11.2.0 (`github.com/cucumber/tag-expressions/go/v11`) |
| MCP | 2026-07-28, plus 2025-11-25, 2025-06-18, 2025-03-26 and 2024-11-05 clients, on the [official Go SDK](https://github.com/modelcontextprotocol/go-sdk) v1.9.1 |

The server reports the Gherkin version it was built with in its
`server/discover` (or `initialize`) instructions, in its description, and in
`spooky-gherkin -version`.

[Dependabot](.github/dependabot.yml) opens a pull request for each new release
within a major version. A new major version is a new module path
(`gherkin/go/v44`), which Dependabot does not offer, so moving to one is a
deliberate change: update the import paths, run `scripts/fetch-testdata.sh`,
and the corpus tests confirm the parser against Cucumber's testdata at the new
tag.

## Tools

All five tools are read-only, idempotent and closed-world, declare an input and
an output schema, and return their result both as `structuredContent` and as
JSON text.

| Tool | What it does |
|---|---|
| `gherkin_parse` | Parses one document into Cucumber's `GherkinDocument` message, plus `parseErrors` with line and column. A document with parse errors is a successful call. |
| `gherkin_compile` | Compiles one document into pickles, the scenarios Cucumber runs: one per Scenario and one per Examples row, with placeholders filled in, Background steps first and tags inherited. `tag_expression` filters them with a [Cucumber tag expression](https://cucumber.io/docs/cucumber/api/#tag-expressions). |
| `gherkin_validate` | Checks a document against the [Gherkin reference](https://cucumber.io/docs/gherkin/reference/), below, and an optional caller policy on tags and scenarios. |
| `gherkin_extract_markdown` | Finds each ```` ```gherkin ```` (or `~~~gherkin`) fenced code block of a Markdown document, at any depth, and parses each as its own document, with the Markdown line of its fence. |
| `gherkin_languages` | Lists the 80 spoken languages of Cucumber's `gherkin-languages.json`, or one language's keywords. |

`syntax` is `gherkin` (the default), `markdown` (Markdown with Gherkin), or,
for `gherkin_validate`, `markdown_code_blocks`. `default_language` is the
language of a document without a `# language:` header, `en` by default.

### Validation rules

Each problem cites the section of the reference it comes from. Errors make
`valid` false; warnings are the reference's guidance.

| Rule | Severity | Reference |
|---|---|---|
| `parse-error` | error | [Gherkin reference](https://cucumber.io/docs/gherkin/reference/) |
| `scenario-outline-without-examples` | error | [Scenario Outline](https://cucumber.io/docs/gherkin/reference/#scenario-outline) |
| `no-feature` | warning | [Feature](https://cucumber.io/docs/gherkin/reference/#feature) |
| `rule-without-scenarios` | warning | [Rule](https://cucumber.io/docs/gherkin/reference/#rule) |
| `background-without-steps` | warning | [Background](https://cucumber.io/docs/gherkin/reference/#background) |
| `background-too-long` (more than 4 steps) | warning | [Tips for using Background](https://cucumber.io/docs/gherkin/reference/#tips-for-using-background) |
| `background-step-not-given` | warning | [Background](https://cucumber.io/docs/gherkin/reference/#background) |
| `examples-without-rows` | warning | [Scenario Outline](https://cucumber.io/docs/gherkin/reference/#scenario-outline) |
| `placeholder-without-column` | warning | [Scenario Outline](https://cucumber.io/docs/gherkin/reference/#scenario-outline) |
| `example-step-count` (outside 3-5) | warning | [Example](https://cucumber.io/docs/gherkin/reference/#example) |
| `first-step-conjunction` (`And`/`But` first) | warning | [And, But](https://cucumber.io/docs/gherkin/reference/#and-but) |
| `same-text-different-keyword` | warning | [Steps](https://cucumber.io/docs/gherkin/reference/#steps) |
| `language-header-position` | warning | [Spoken Languages](https://cucumber.io/docs/gherkin/reference/#spoken-languages) |

A placeholder missing from an Examples table is reported once per table, at its
first use. Checking stops after 1000 problems, ending the list with a
`too-many-problems` warning, so the work stays linear in the document's size.

A `policy` adds the caller's own rules, reported as errors with source
`policy`:

```json
{
  "required_tag_prefixes": ["@story:", "@priority:"],
  "unique_tag_prefixes": ["@story:"],
  "allowed_tag_values": { "@priority:": ["high", "low"] },
  "require_scenarios": true
}
```

With `markdown_code_blocks`, each block is a document, unique tags are unique
across blocks, and every line is a line of the Markdown.

## Markdown with Gherkin

Cucumber implements Markdown with Gherkin in JavaScript; its Go module has
none. The [`markdown`](markdown/matcher.go) package is a port of the JavaScript
`GherkinInMarkdownTokenMatcher` that plugs into Cucumber's Go parser. It is
tested three ways: against Cucumber's corpus (every `.feature.md` file's
tokens, AST and pickles), against documents parsed by
`@cucumber/gherkin` 43.1.1 in JavaScript
([`markdown/testdata`](markdown/testdata), regenerated by `generate.mjs`), and
by mutation: each of its rules, changed, fails a test.

It follows the JavaScript implementation where that and
`MARKDOWN_WITH_GHERKIN.md` differ:

- Table rows are indented 2 to 5 spaces; the GFM delimiter row is skipped.
- Doc strings are ```` ``` ```` fences only, not `"""`.
- Tags are written in backticks: `` `@tag` ``.
- There is no `# language:` header: pass `default_language`.
- A code fence in a Feature's prose becomes the Feature's description, as it
  does in JavaScript.

## Run it

```sh
go install github.com/spooky-labs/spooky-gherkin/cmd/spooky-gherkin@latest

spooky-gherkin                        # stdio
spooky-gherkin -http 127.0.0.1:3917   # Streamable HTTP at /mcp, health at /healthz
```

The [Dockerfile](Dockerfile) builds a static binary on distroless, run as
`/spooky-gherkin -http :8080` with `MCP_ALLOWED_HOSTS` set to the Service's
name.

| Environment | Default | |
|---|---|---|
| `SPOOKY_GHERKIN_RATE_LIMIT` | `600` | Tool calls a minute, per server; `0` for no limit. |
| `MCP_ALLOWED_HOSTS` | | Comma-separated `Host` values. Required to listen on anything but loopback. |
| `MCP_ALLOWED_ORIGINS` | | Comma-separated origins allowed besides the server's own. |

Over HTTP the server is stateless, as MCP 2026-07-28 has it. It refuses a
cross-origin request (403), a `Host` outside `MCP_ALLOWED_HOSTS` (403), and a
body over 8 MiB; a document is at most 1 MiB. It declares the `tools`
capability only, and answers methods of every other capability with *Method
not found*.

## Conformance

CI runs the official
[MCP conformance suite](https://github.com/modelcontextprotocol/conformance)
(`@modelcontextprotocol/conformance` 0.2.0-alpha.12, `--suite all`) against the
built server at 2026-07-28 and 2025-11-25. The checks it is expected to fail,
each listed in [`conformance/baseline.yml`](conformance/baseline.yml), need
features a Gherkin tool server does not have: the suite's own diagnostic tools,
resources, prompts, logging, completion, sampling or elicitation. Every other
check passes, `wire-schema-valid` (each message against the specification's
schema) among them.

## Develop

```sh
scripts/fetch-testdata.sh   # Cucumber's corpus at the gherkin version go.mod requires
go test -race ./...
```

## License

[MIT](LICENSE). `parse/corpus_test.go` adapts Cucumber's token formatter, and
`markdown/matcher.go` ports Cucumber's Markdown token matcher; both are MIT,
Copyright (c) 2017 Cucumber Ltd, Gaspar Nagy, Björn Rasmusson, Peter Sergeant,
and contributors.
