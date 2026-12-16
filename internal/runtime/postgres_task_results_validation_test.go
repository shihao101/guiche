package runtime

import (
	"reflect"
	"testing"
)

func TestNormalizeEvidenceReferencesTrimsCanonicalIDs(t *testing.T) {
	got, err := normalizeEvidenceReferences([]string{" evidence-1 ", "evidence-2"})
	if err != nil {
		t.Fatalf("normalizeEvidenceReferences returned error: %v", err)
	}
	want := []string{"evidence-1", "evidence-2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("normalized Evidence IDs = %#v, want %#v", got, want)
	}
}

func TestNormalizeEvidenceReferencesRejectsEmptyAndDuplicateIDs(t *testing.T) {
	for _, input := range [][]string{
		{""},
		{"   "},
		{"evidence-1", " evidence-1 "},
	} {
		if _, err := normalizeEvidenceReferences(input); err == nil {
			t.Errorf("normalizeEvidenceReferences(%#v) accepted invalid references", input)
		}
	}
}

func TestNormalizeEvidenceReferencesAllowsEmptyOptionalList(t *testing.T) {
	got, err := normalizeEvidenceReferences(nil)
	if err != nil {
		t.Fatalf("empty optional reference list returned error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("normalized empty references = %#v, want empty", got)
	}
}
