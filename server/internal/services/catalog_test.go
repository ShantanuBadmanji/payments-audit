package services

import (
	"testing"

	"pams/internal/apperr"
	"pams/internal/httpx"
)

func ptr[T any](v T) *T { return &v }

// fieldErrors normalizes then validates in, returning the per-field errors.
func fieldErrors(t *testing.T, in interface {
	Normalize()
}) map[string]string {
	t.Helper()
	in.Normalize()
	err := httpx.Validate(in)
	if err == nil {
		return nil
	}
	ae, ok := apperr.As(err)
	if !ok {
		t.Fatalf("unexpected error type: %v", err)
	}
	return ae.Fields
}

func TestCustomerInputNormalizeAndValidate(t *testing.T) {
	in := &CustomerInput{
		DisplayName:    "  Alice   Smith ",
		Slug:           " Alice Smith!! ",
		Tags:           []string{"VIP", "vip ", "", "Regular Customer"},
		AssociationIDs: []string{"65A1B2C3D4E5F60718293A4B", "65a1b2c3d4e5f60718293a4b"},
	}
	if errs := fieldErrors(t, in); errs != nil {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if in.DisplayName != "Alice Smith" || in.Slug != "alice-smith" {
		t.Errorf("not normalized: %+v", in)
	}
	if len(in.Tags) != 2 || in.Tags[0] != "vip" || in.Tags[1] != "regular-customer" {
		t.Errorf("tags: %v", in.Tags)
	}
	if len(in.AssociationIDs) != 1 {
		t.Errorf("association ids not de-duplicated: %v", in.AssociationIDs)
	}

	errs := fieldErrors(t, &CustomerInput{DisplayName: "", Slug: "!!!", AssociationIDs: []string{"nope"}})
	for _, f := range []string{"displayName", "slug", "associationIds[0]"} {
		if _, ok := errs[f]; !ok {
			t.Errorf("missing error for %s: %v", f, errs)
		}
	}
}

func TestCustomerPatchValidation(t *testing.T) {
	// Absent fields are fine.
	if errs := fieldErrors(t, &CustomerPatch{}); errs != nil {
		t.Fatalf("empty patch: %v", errs)
	}
	// Present-but-blank name and junk slug are rejected; the rules dive
	// through the pointers.
	errs := fieldErrors(t, &CustomerPatch{
		DisplayName:    ptr("   "),
		Slug:           ptr("***"),
		AssociationIDs: ptr([]string{"bad"}),
		Tags:           ptr(make([]string, 21)), // 21 tags of which all are empty: dropped by Normalize
	})
	for _, f := range []string{"displayName", "slug", "associationIds[0]"} {
		if _, ok := errs[f]; !ok {
			t.Errorf("missing error for %s: %v", f, errs)
		}
	}
	if _, ok := errs["tags"]; ok {
		t.Errorf("empty tags should be dropped before validation: %v", errs)
	}
}

func TestItemInputValidation(t *testing.T) {
	ok := &ItemInput{Name: " Iced  Latte ", Price: ptr(int64(0)), Group: "Cold Drinks", Tags: []string{"Iced"}}
	if errs := fieldErrors(t, ok); errs != nil {
		t.Fatalf("free item should be valid: %v", errs)
	}
	if ok.Name != "Iced Latte" || ok.Group != "cold-drinks" || ok.Tags[0] != "iced" {
		t.Errorf("not normalized: %+v", ok)
	}

	errs := fieldErrors(t, &ItemInput{Name: "X", Group: "!!"})
	if errs["price"] != "is required" {
		t.Errorf("missing price must be required, got %v", errs)
	}
	if _, ok := errs["group"]; !ok {
		t.Errorf("punctuation-only group must be rejected: %v", errs)
	}

	errs = fieldErrors(t, &ItemInput{Name: "X", Group: "g", Price: ptr(int64(-1))})
	if _, ok := errs["price"]; !ok {
		t.Errorf("negative price must be rejected: %v", errs)
	}
	errs = fieldErrors(t, &ItemPatch{Price: ptr(int64(MaxPrice + 1))})
	if _, ok := errs["price"]; !ok {
		t.Errorf("price above max must be rejected: %v", errs)
	}
	if errs := fieldErrors(t, &ItemPatch{Price: ptr(int64(MaxPrice))}); errs != nil {
		t.Errorf("max price must be accepted: %v", errs)
	}
}

func TestPageOf(t *testing.T) {
	rows := []string{"a", "b", "c"}
	p := pageOf(rows, 2, func(s string) string { return s })
	if len(p.Items) != 2 || p.NextCursor != "b" {
		t.Errorf("got %+v", p)
	}
	p = pageOf(rows[:2], 2, func(s string) string { return s })
	if len(p.Items) != 2 || p.NextCursor != "" {
		t.Errorf("last page must have no cursor: %+v", p)
	}
}
