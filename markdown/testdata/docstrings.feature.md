# Feature: Doc Strings

## Scenario: Fenced code blocks are doc strings

* Given a doc string with a media type
```json
{"a": 1}
```
* And a longer fence holds a shorter one
`````markdown
```gherkin
Feature: inner
```
`````
* And an indented fence removes its indent
    ```
    line one
      line two
  line three
    ```
* And a fence closes only on exactly its own backticks
```
``` not a close
````
```
* And triple quotes are not a doc string in Markdown
"""
prose
"""
* Then a tilde fence is not a doc string either
~~~
prose
~~~
