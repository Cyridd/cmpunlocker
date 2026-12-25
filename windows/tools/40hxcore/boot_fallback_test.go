package hxcore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBootFallbackUpgrade(t *testing.T) {
	const old = "MZ CMPUNLOCKER: BEGIN control=old CMPUNLOCKER: TRANSACTION "
	for _, tc := range []struct {
		name, primary, current, backup string
		create, refuse                 bool
	}{
		{"no fallback", "", "", "", false, false},
		{"original loader", "", "original", "", true, false},
		{"upgrade without original", old, old, "", false, false},
		{"upgrade with original", old, old, "original", false, false},
		{"another loader", old, "other", "original", false, true},
		{"old unlock backup", old, old, old, false, true},
		{"unknown primary", "", old, "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			primary, fallback, backup := filepath.Join(dir, "unlock"), filepath.Join(dir, "fallback"), filepath.Join(dir, "backup")
			for path, content := range map[string]string{primary: tc.primary, fallback: tc.current, backup: tc.backup} {
				if content != "" {
					if err := os.WriteFile(path, []byte(content), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			made, err := PrepareBootFallback(primary, fallback, backup, []byte("next"))
			if made != tc.create || (err != nil) != tc.refuse {
				t.Fatalf("created=%t err=%v", made, err)
			}
			check := func(path, want string) {
				t.Helper()
				data, err := os.ReadFile(path)
				if want == "" && os.IsNotExist(err) {
					return
				}
				if err != nil || want == "" || string(data) != want {
					t.Fatalf("%s: got %q, %v", path, data, err)
				}
			}
			check(primary, tc.primary)
			check(fallback, tc.current)
			want := tc.backup
			if tc.create {
				want = tc.current
			}
			check(backup, want)
			if tc.backup != "" {
				err := restoreBootFallback(fallback, backup, []byte(tc.primary))
				if (err != nil) != tc.refuse {
					t.Fatalf("restore: %v", err)
				}
				if tc.refuse {
					check(fallback, tc.current)
					check(backup, tc.backup)
				} else {
					check(fallback, tc.backup)
					check(backup, "")
				}
			}
		})
	}
}
