package httpx

import (
	"net/http/httptest"
	"strings"
	"testing"

	"pams/internal/apperr"
)

type signup struct {
	Name     string `json:"name" validate:"required,max=5"`
	Currency string `json:"currency" validate:"required,currency"`
	TZ       string `json:"timezone" validate:"required,iana_tz"`
	Lines    []line `json:"lines" validate:"required,min=1,dive"`
}

type line struct {
	ItemID string `json:"itemId" validate:"required,objectid"`
	Qty    int    `json:"quantity" validate:"gte=1,lte=999"`
}

func (s *signup) Normalize() { s.Currency = strings.ToUpper(s.Currency) }

func decode(body string) (*signup, error) {
	req := httptest.NewRequest("POST", "/", strings.NewReader(body))
	var s signup
	err := Decode(httptest.NewRecorder(), req, &s)
	return &s, err
}

func TestDecodeOK(t *testing.T) {
	s, err := decode(`{"name":"abc","currency":"usd","timezone":"Asia/Kolkata","lines":[{"itemId":"65b3f7edd9bfca00daa6e3b3","quantity":2}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if s.Currency != "USD" {
		t.Fatal("Normalize not applied before validation")
	}
}

func TestDecodeFieldErrors(t *testing.T) {
	_, err := decode(`{"name":"toolong","currency":"XXQ","timezone":"Local","lines":[{"itemId":"nope","quantity":0}]}`)
	ae, ok := apperr.As(err)
	if !ok || ae.Status != 400 {
		t.Fatalf("want 400 apperr, got %v", err)
	}
	for _, k := range []string{"name", "currency", "timezone", "lines[0].itemId", "lines[0].quantity"} {
		if _, ok := ae.Fields[k]; !ok {
			t.Errorf("missing field error for %q in %v", k, ae.Fields)
		}
	}
}

func TestDecodeRejects(t *testing.T) {
	for name, body := range map[string]string{
		"empty":         ``,
		"syntax":        `{"name":`,
		"unknown field": `{"name":"a","bogus":1}`,
		"two objects":   `{"name":"a"}{"name":"b"}`,
		"wrong type":    `{"name":5}`,
	} {
		_, err := decode(body)
		if ae, ok := apperr.As(err); !ok || ae.Status != 400 {
			t.Errorf("%s: want 400, got %v", name, err)
		}
	}
}
