// Writes the expected messages for each *.feature.md here with Cucumber's
// JavaScript Gherkin, the reference implementation of Markdown with Gherkin,
// at the version go.mod pins for Go. matcher_test.go checks the Go port
// against them.
//
//   dir=$(mktemp -d) && npm install --prefix "$dir" @cucumber/gherkin@<version> @cucumber/messages
//   node markdown/testdata/generate.mjs "$dir"
//
// A file named *.<code>.feature.md is parsed in that language; others in en.
import { readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'

const modules = join(process.argv[2] ?? '.', 'node_modules')
const { generateMessages } = await import(pathToFileURL(join(modules, '@cucumber/gherkin/dist/index.js')).href)
const { IdGenerator, SourceMediaType } = await import(pathToFileURL(join(modules, '@cucumber/messages/dist/index.js')).href)
const { version } = JSON.parse(readFileSync(join(modules, '@cucumber/gherkin/package.json'), 'utf8'))

const here = import.meta.dirname
for (const name of readdirSync(here).filter((f) => f.endsWith('.feature.md')).sort()) {
  const language = name.match(/\.([a-z-]+)\.feature\.md$/)?.[1] ?? 'en'
  const envelopes = generateMessages(readFileSync(join(here, name), 'utf8'), name, SourceMediaType.TEXT_X_CUCUMBER_GHERKIN_MARKDOWN, {
    defaultDialect: language,
    includeSource: false,
    includeGherkinDocument: true,
    includePickles: true,
    newId: IdGenerator.incrementing(),
  })
  writeFileSync(join(here, `${name}.ndjson`), envelopes.map((e) => JSON.stringify(e)).join('\n') + '\n')
  console.log(`${name}: ${envelopes.length} messages (@cucumber/gherkin ${version}, ${language})`)
}
