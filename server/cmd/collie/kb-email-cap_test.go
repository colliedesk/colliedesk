package main

import (
	"testing"
)

func TestKBEmailCapsAre20And100UnlessTheServerSaysOtherwise(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(name string) string { return values[name] }
	}
	const sender, workspace = "kb_email.max_per_sender_per_hour", "kb_email.max_per_workspace_per_hour"
	for _, tc := range []struct {
		values            map[string]string
		perSender, perWsp int
	}{
		{nil, 20, 100},
		{map[string]string{sender: "5", workspace: " 50 "}, 5, 50},
		{map[string]string{sender: "1", workspace: "10000"}, 1, 10000},
	} {
		built, err := buildConfig(env(tc.values), nil)
		if err != nil {
			t.Fatalf("%v: %v", tc.values, err)
		}
		if hot := hotSettings(built); hot.KBEmailPerSender != tc.perSender || hot.KBEmailPerWorkspace != tc.perWsp {
			t.Errorf("%v: hot caps %d/%d, want %d/%d", tc.values, hot.KBEmailPerSender, hot.KBEmailPerWorkspace, tc.perSender, tc.perWsp)
		}
	}
	for _, key := range []string{sender, workspace} {
		for _, bad := range []string{"0", "-1", "10001", "twenty", "2.5"} {
			if _, err := kbEmailCapsFromEnv(env(map[string]string{key: bad})); err == nil || err.Error() != key+" must be a whole number of mails from 1 to 10000" {
				t.Errorf("%s=%q: got %v, want the range error naming the setting", key, bad, err)
			}
		}
	}
}
