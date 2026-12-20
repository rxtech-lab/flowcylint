package engine

import "testing"

func TestPolicyUpdatesTriggerFullScan(t *testing.T) {
	for _, ext := range []string{"yaml", "yml", "json"} {
		file := ".flowcycode/lint." + ext
		if scoped := changes(t.Context(), ".", []string{file}, false); scoped != nil {
			t.Errorf("policy edit only triggered a partial scan: %v", scoped)
		}
		if ignored(file, false, nil) || !ignored(file+".lock", false, nil) {
			t.Errorf("incorrect inventory filtering for %s", file)
		}
	}
}
