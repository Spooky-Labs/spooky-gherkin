`@feature` `@story:catalog` `@priority:high`
# Feature: Tags

Tags are wrapped in single backticks, on the line above the keyword.

@not-a-tag
`@rule`
## Rule: A rule

### Background:

* Given a background step

`@scenario` text between `@second` tags, and `@with space` inside backticks
### Scenario: Tagged

* Given a step

`@outline`
### Scenario Outline: Tagged examples

* Given <x>

`@examples-one`
#### Examples: first

  | x |
  | - |
  | 1 |

`@examples-two` `@two`
#### Examples: second

  | x |
  | - |
  | 2 |
