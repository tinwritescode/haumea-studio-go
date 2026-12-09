package desktopassets

import "testing"

func TestAssetsNonNil(t *testing.T) {
	if Assets() == nil {
		t.Fatalf("expected non-nil fs.FS")
	}
}
