package experience

import (
	"slices"
	"testing"
)

func TestRetiredImageIDs(t *testing.T) {
	current := testIdentity(t, "a", true)
	previous := testIdentity(t, "b", true)
	yoby := testIdentity(t, "c", true)
	retire := testIdentity(t, "d", true)
	other := testIdentity(t, "e", true)
	local := testIdentity(t, "f", false)
	records := []Record{(Record{}).Upgrade(previous).Upgrade(current), {}}
	retired := []Identity{other, previous, local, yoby, retire, other, current}
	want := []string{retire.ID(), other.ID()}
	if got := RetiredImageIDs(retired, records, true, yoby); !slices.Equal(got, want) {
		t.Fatalf("imágenes candidatas = %v, se esperaba %v", got, want)
	}
	if got := RetiredImageIDs(retired, records, false, yoby); len(got) != 0 {
		t.Fatalf("inventario incompleto: imágenes candidatas = %v", got)
	}
}
