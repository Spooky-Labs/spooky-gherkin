package markdown

import (
	"reflect"
	"testing"
)

func TestCodeBlocks(t *testing.T) {
	md := "# A product spec\n" + // 1
		"\n" + // 2
		"```gherkin\n" + // 3
		"Feature: One\n" + // 4
		"  Scenario: A\n" + // 5
		"```\n" + // 6
		"\n" + // 7
		"- A list item:\n" + // 8
		"\n" + // 9
		"  ~~~ Gherkin extra words\n" + // 10
		"  Feature: Two\n" + // 11
		"  ~~~\n" + // 12
		"\n" + // 13
		"> ```gherkin\n" + // 14
		"> Feature: Three\n" + // 15
		"> ```\n" + // 16
		"\n" + // 17
		"```js\n" + // 18
		"Feature: not gherkin\n" + // 19
		"```\n" + // 20
		"\n" + // 21
		"    ```gherkin\n" + // 22: an indented code block, not a fence
		"    Feature: indented\n" + // 23
		"    ```\n" + // 24
		"\n" + // 25
		"````markdown\n" + // 26
		"```gherkin\n" + // 27: inside another code block
		"Feature: nested\n" + // 28
		"```\n" + // 29
		"````\n" + // 30
		"\n" + // 31
		"```gherkin\n" + // 32
		"```\n" // 33: empty
	want := []CodeBlock{
		{0, 3, 3, "Feature: One\n  Scenario: A\n"},
		{1, 10, 10, "Feature: Two\n"},
		{2, 14, 14, "Feature: Three\n"},
		{3, 32, 32, ""},
	}
	if got := CodeBlocks(md); !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v\nwant %#v", got, want)
	}
	if got := CodeBlocks("no code\r\n```gherkin\r\nFeature: CRLF\r\n```\r\n"); len(got) != 1 || got[0].FenceLine != 2 {
		t.Errorf("CRLF: %#v", got)
	}
}
