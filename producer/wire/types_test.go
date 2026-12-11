package wire

import (
	"encoding/json"
	"testing"
)

// TestDecodeCallToolResult decodes a result with every block type and keeps
// structuredContent as the bytes received.
func TestDecodeCallToolResult(t *testing.T) {
	src := `{"resultType":"complete","content":[
	  {"type":"text","text":"hello","annotations":{"audience":["user"]}},
	  {"type":"image","data":"AAAA","mimeType":"image/png"},
	  {"type":"audio","data":"BBBB","mimeType":"audio/wav"},
	  {"type":"resource","resource":{"uri":"file:///a.txt","mimeType":"text/plain","text":"a"}},
	  {"type":"resource_link","uri":"file:///b.txt","name":"b","description":"B","size":3}
	],"structuredContent":{"b":1,"a":"x"},"isError":false}`
	var r CallToolResult
	if err := json.Unmarshal([]byte(src), &r); err != nil {
		t.Fatal(err)
	}
	if !r.Complete() || len(r.Content) != 5 || r.IsError {
		t.Fatalf("decoded %+v", r)
	}
	if string(r.StructuredContent) != `{"b":1,"a":"x"}` {
		t.Errorf("structuredContent bytes changed: %s", r.StructuredContent)
	}
	if !r.Content[0].Annotations.UserOnly() || r.Content[3].Annotations.UserOnly() {
		t.Error("UserOnly")
	}
	if r.Content[3].Resource.URI != "file:///a.txt" || *r.Content[4].Size != 3 {
		t.Error("resource fields")
	}
}

func TestComplete(t *testing.T) {
	for in, want := range map[string]bool{"": true, "complete": true, "input_required": false} {
		if (&CallToolResult{ResultType: in}).Complete() != want {
			t.Errorf("Complete(%q) != %v", in, want)
		}
	}
}

func TestUserOnly(t *testing.T) {
	cases := map[string]bool{
		`null`: false, `{}`: false, `{"audience":[]}`: false,
		`{"audience":["user"]}`: true, `{"audience":["user","assistant"]}`: false, `{"audience":["assistant"]}`: false,
	}
	for src, want := range cases {
		var a *Annotations
		if err := json.Unmarshal([]byte(src), &a); err != nil {
			t.Fatal(err)
		}
		if a.UserOnly() != want {
			t.Errorf("UserOnly(%s) != %v", src, want)
		}
	}
}

func TestPromptMessageBlocks(t *testing.T) {
	var r GetPromptResult
	src := `{"messages":[
	  {"role":"user","content":{"type":"text","text":"hi"}},
	  {"role":"assistant","content":[{"type":"text","text":"a"},{"type":"resource","resource":{"uri":"file:///x","text":"x"}}]}
	]}`
	if err := json.Unmarshal([]byte(src), &r); err != nil {
		t.Fatal(err)
	}
	one, err := r.Messages[0].Blocks()
	if err != nil || len(one) != 1 || one[0].Text != "hi" {
		t.Errorf("one: %+v %v", one, err)
	}
	many, err := r.Messages[1].Blocks()
	if err != nil || len(many) != 2 || many[1].Resource.URI != "file:///x" {
		t.Errorf("many: %+v %v", many, err)
	}
	if _, err := (PromptMessage{Content: json.RawMessage(`5`)}).Blocks(); err == nil {
		t.Error("number accepted as content")
	}
}
