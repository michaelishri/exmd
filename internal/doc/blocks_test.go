package doc

import (
	"reflect"
	"testing"
)

func TestParseFenceInfo(t *testing.T) {
	tests := []struct {
		info      string
		lang      string
		matched   bool
		oldStyle  bool
		wantAttrs []BlockAttribute
		badQuote  string
	}{
		{info: "bash exec", lang: "bash", matched: true},
		{info: "python3 exec", lang: "python3", matched: true},
		{info: "python exec", lang: "python", matched: true},
		{info: "bash exec ", lang: "bash", matched: true},
		{info: " bash\texec", lang: "bash", matched: true},
		{info: "bash   exec   tail=6", lang: "bash", matched: true, wantAttrs: []BlockAttribute{{Key: "tail", Value: "6"}}},
		{info: "bash exec a=1 b=2", lang: "bash", matched: true, wantAttrs: []BlockAttribute{{Key: "a", Value: "1"}, {Key: "b", Value: "2"}}},
		{info: `bash exec title="Deploy the API" tail=3`, lang: "bash", matched: true,
			wantAttrs: []BlockAttribute{{Key: "title", Value: "Deploy the API"}, {Key: "tail", Value: "3"}}},
		{info: `bash exec empty=""`, lang: "bash", matched: true, wantAttrs: []BlockAttribute{{Key: "empty", Value: ""}}},
		{info: "bash exec a=b=c", lang: "bash", matched: true, wantAttrs: []BlockAttribute{{Key: "a", Value: "b=c"}}},
		{info: "bash exec loose", lang: "bash", matched: true, wantAttrs: []BlockAttribute{{Key: "loose", Malformed: true}}},
		{info: "bash exec =6", lang: "bash", matched: true, wantAttrs: []BlockAttribute{{Key: "", Value: "6", Malformed: true}}},
		{info: `bash exec title="open`, lang: "bash", matched: true, badQuote: `title="open`},
		{info: "node-js exec", lang: "node-js", matched: true},
		{info: "bash:exec", lang: "bash", matched: true, oldStyle: true},
		{info: "python3:exec tail=2", lang: "python3", matched: true, oldStyle: true},
		{info: "bash"},
		{info: "exec"},
		{info: "exec bash"},
		{info: "bash execute"},
		{info: "bash title=x exec"},
		{info: "bash:execute"},
		{info: "9lang exec"},
		{info: ""},
	}
	for _, tt := range tests {
		got := parseFenceInfo(tt.info)
		want := fenceInfo{lang: tt.lang, attrs: tt.wantAttrs, matched: tt.matched, oldStyle: tt.oldStyle, badQuote: tt.badQuote}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("parseFenceInfo(%q) = %+v, want %+v", tt.info, got, want)
		}
	}
}
