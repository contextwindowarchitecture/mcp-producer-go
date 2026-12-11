package canon

import "testing"

// The worked example in guides/mcp.md: the canonical structuredContent and
// its hash.
const (
	exampleBody = `{"days_since_purchase":12,"order_id":"8821","total":240}`
	exampleHash = "sha256:59027491febeb808ec68b74b062341be06cb5ee271438f72b2ab758a6b547251"
)

func TestJSONOrdersKeysAndDropsWhitespace(t *testing.T) {
	got, err := JSON([]byte(`{ "order_id": "8821", "total": 240, "days_since_purchase": 12 }`))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != exampleBody {
		t.Errorf("got %s", got)
	}
	if Version(got) != exampleHash {
		t.Errorf("hash %s", Version(got))
	}
}

func TestMarshalStruct(t *testing.T) {
	type s struct {
		Z int    `json:"z"`
		A string `json:"a"`
	}
	got, err := Marshal(s{Z: 1, A: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"a":"x","z":1}` {
		t.Errorf("got %s", got)
	}
}

func TestNumbersAndStrings(t *testing.T) {
	cases := map[string]string{
		`1.0`:                        `1`,
		`1e2`:                        `100`,
		`0.1`:                        `0.1`,
		`"é\n"`:                      `"é\n"`,
		`[true,null]`:                `[true,null]`,
		`{"b":{"d":1,"c":2},"a":[]}`: `{"a":[],"b":{"c":2,"d":1}}`,
	}
	for in, want := range cases {
		got, err := JSON([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("JSON(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestInvalidJSON(t *testing.T) {
	if _, err := JSON([]byte(`{`)); err == nil {
		t.Error("no error for truncated JSON")
	}
}
