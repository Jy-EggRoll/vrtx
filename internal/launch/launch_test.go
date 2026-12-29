package launch

import (
	"reflect"
	"testing"
)

func TestParseMode(t *testing.T) {
	cases := []struct {
		args []string
		want Mode
	}{
		{nil, ModeSettings},
		{[]string{"--page=logs"}, ModeSettings},
		{[]string{"--core"}, ModeCore},
		{[]string{"--settings"}, ModeSettings},
		{[]string{"--settings", "--page=logs", "--check-updates"}, ModeSettings},
		{[]string{"--core", "--settings"}, ModeCore},
		{[]string{"--cleanup-bridge"}, ModeMaintenance},
		{[]string{"--core", "--cleanup-bridge"}, ModeMaintenance},
		{[]string{"--settings", "--cleanup-bridge"}, ModeMaintenance},
		{[]string{"--cleanup-bridge-all"}, ModeSettings},
	}
	for _, tc := range cases {
		if got, _ := Parse(tc.args); got != tc.want {
			t.Errorf("Parse(%v) mode = %v, want %v", tc.args, got, tc.want)
		}
	}
}

func TestOptionsFromArgsAndArgs(t *testing.T) {
	got := OptionsFromArgs([]string{"--settings", "--page=logs", "--check-updates"})
	want := Options{Page: PageLogs, CheckUpdates: true}
	if got != want {
		t.Fatalf("OptionsFromArgs = %+v, want %+v", got, want)
	}
	if args := want.Args(); !reflect.DeepEqual(args, []string{"--settings", "--page=logs", "--check-updates"}) {
		t.Fatalf("Args = %v", args)
	}
	if got := OptionsFromArgs([]string{"--settings", "--page=unknown"}); got.Page != PageSettings {
		t.Fatalf("unknown page = %q, want settings", got.Page)
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	in := Options{Page: PageLogs, CheckUpdates: true}
	if got := Decode(in.Encode()); got != in {
		t.Fatalf("Decode(Encode) = %+v, want %+v", got, in)
	}
	if got := Decode([]byte("{")); got.Page != PageSettings || got.CheckUpdates {
		t.Fatalf("invalid payload = %+v", got)
	}
	if got := Decode(nil); got.Page != PageSettings {
		t.Fatalf("empty payload = %+v", got)
	}
}
