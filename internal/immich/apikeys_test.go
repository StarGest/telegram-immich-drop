package immich

import "testing"

func TestMissingPermissionsAll(t *testing.T) {
	if got := MissingPermissions([]string{"all"}); len(got) != 0 {
		t.Errorf("all should cover everything, missing: %v", got)
	}
}
