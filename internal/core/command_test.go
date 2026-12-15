package core

import (
	"reflect"
	"testing"
)

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		command string
		want    []string
	}{
		{"java -jar server.jar", []string{"java", "-jar", "server.jar"}},
		{"echo 'hello world' \"two words\"", []string{"echo", "hello world", "two words"}},
		{`/opt/my app/bin/start --flag`, []string{"/opt/my", "app/bin/start", "--flag"}},
		{`/opt/my\ app/bin/start`, []string{"/opt/my app/bin/start"}},
		{`C:\servers\paper\server.exe --nogui`, []string{`C:\servers\paper\server.exe`, "--nogui"}},
		{`echo "a \"quoted\" value"`, []string{"echo", `a "quoted" value`}},
		{`echo ''`, []string{"echo", ""}},
	}
	for _, test := range cases {
		got, err := splitCommand(test.command)
		if err != nil {
			t.Errorf("splitCommand(%q) error = %v", test.command, err)
			continue
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("splitCommand(%q) = %#v, want %#v", test.command, got, test.want)
		}
	}
	for _, command := range []string{"", "   ", "'unterminated", `"unterminated`} {
		if _, err := splitCommand(command); err == nil {
			t.Errorf("splitCommand(%q) succeeded", command)
		}
	}
}
