# Feature: Code blocks in the prose

A fenced code block in the Feature's prose, before any scenario:

```js
const notADocString = true
```

More prose.

## Scenario: After the prose

* Given a doc string
```
inside
```
* Then a step

A code block in the prose after the steps:

```
trailing
```
