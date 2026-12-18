package markdown

import (
	"reflect"
	"testing"
)

func TestFencesInDocumentOrder(t *testing.T) {
	md := "# An engineering design\n" + // 1
		"\n" + // 2
		"```gherkin\n" + // 3
		"Feature: One\n" + // 4
		"```\n" + // 5
		"\n" + // 6
		"```yaml openapi\n" + // 7
		"openapi: 3.1.0\n" + // 8
		"```\n" + // 9
		"\n" + // 10
		"- In a list:\n" + // 11
		"\n" + // 12
		"  ~~~TS  Dangerfile \n" + // 13
		"  fail(\"no\")\n" + // 14
		"  ~~~\n" + // 15
		"\n" + // 16
		"```\n" + // 17
		"plain\n" + // 18
		"```\n" + // 19
		"\n" + // 20
		"    ```sql\n" + // 21: an indented code block, not a fence
		"    select 1;\n" + // 22
		"    ```\n" // 23
	want := []Fence{
		{Index: 0, FenceLine: 3, LineOffset: 3, Language: "gherkin", Info: "", Source: "Feature: One\n"},
		{Index: 1, FenceLine: 7, LineOffset: 7, Language: "yaml", Info: "openapi", Source: "openapi: 3.1.0\n"},
		{Index: 2, FenceLine: 13, LineOffset: 13, Language: "ts", Info: "Dangerfile", Source: "fail(\"no\")\n"},
		{Index: 3, FenceLine: 17, LineOffset: 17, Language: "", Info: "", Source: "plain\n"},
	}
	if got := Fences(md); !reflect.DeepEqual(got, want) {
		t.Fatalf("Fences:\n got %+v\nwant %+v", got, want)
	}
}

func TestCodeBlocksCountOnlyGherkin(t *testing.T) {
	md := "```sql\nselect 1;\n```\n\n```gherkin\nFeature: One\n```\n"
	got := CodeBlocks(md)
	if len(got) != 1 || got[0].Index != 0 || got[0].FenceLine != 5 {
		t.Fatalf("CodeBlocks = %+v, want one block, index 0, fence line 5", got)
	}
}
