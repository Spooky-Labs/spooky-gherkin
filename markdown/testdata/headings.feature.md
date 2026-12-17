# language: fr
Feature: is not a heading here, so this first line names the Feature

Keywords need a Markdown heading, one to six #, then a space.

####### Scenario: seven hashes is prose
#Scenario: no space is prose

## Background: before the scenarios

* Given steps

###### Scenario: six hashes

+ Given a plus bullet
- When a minus bullet
* Then a star bullet
*And no space after the bullet
  * But an indented bullet
* * a star step keyword is not a step in Markdown
Given without a bullet is prose
1. Given an ordered list item is prose

## Scenario Outline: An outline

* Given <a>

## Examples:

  | a |
  | - |
  | 1 |

# Rule: A rule

## Example: Example is a Scenario keyword

* Given a step
