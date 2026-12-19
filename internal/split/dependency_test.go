package split

import (
	"fmt"
	"testing"
)

func TestDeclineReboundReferences(t *testing.T) {
	for _, tc := range []struct{ name, dependency, body string }{
		{"renaming would introduce recursion", "func Value0() int { return 5 }", "func value0() int { return Value0() }"},
		{"a builtin is shadowed in the same file", "", `func len(s string) int { return 99 }
func Value0() int { return len("abc") }`},
		{"a builtin is shadowed in the original package", "func len(s string) int { return 99 }", "func Value0() int { return len(\"abc\") }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixture(t)
			writeTest(t, root, "lib/value00.go", "package lib\n"+tc.body)
			writeTest(t, root, "lib/value01.go", "package lib\nfunc Value1() int { return 1 }")
			writeTest(t, root, "lib/value02.go", "package lib\n"+tc.dependency+"\nconst A = 1")
			for i := 3; i < 21; i++ {
				writeTest(t, root, fmt.Sprintf("lib/value%02d.go", i), fmt.Sprintf("package lib\nconst Item%d = %d", i, i))
			}
			writeTest(t, root, "main.go", "package main\nfunc main() {}")
			if CanReview(t.Context(), root, "lib", 20) {
				t.Error("offered a split that would change identifier binding")
			}
			if _, err := Preview(t.Context(), root, "lib", 20); err == nil {
				t.Fatal("isolated build succeeded but the moved function would behave differently")
			}
		})
	}
}
