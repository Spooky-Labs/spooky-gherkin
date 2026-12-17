# Feature: Tables

Data Tables and Examples tables are GFM tables indented 2-5 spaces.

| an | unindented | table |
| -- | ---------- | ----- |
| is | just       | prose |

## Scenario: Indented tables are data tables

* Given a table indented two spaces
  | a | b |
  | - | - |
  | 1 | 2 |
* And a table indented five spaces
     | c |
     | 3 |
* And a table indented six spaces is prose
      | d |
* And a table with aligned columns
  | left | centre | right |
  | :--- | :----: | ----: |
  | x    | y      | z     |
* Then cells keep escapes
  | a \| pipe | a \\ backslash | a \n newline | a \t tab |

## Scenario Outline: Examples tables

* Given <count> cucumbers

### Examples: indented

  | count |
  | ----- |
  | 1     |
  | 2     |

### Examples: not indented

| count |
| ----- |
| 3     |
