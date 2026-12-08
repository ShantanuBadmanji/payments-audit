// Package httpx holds HTTP plumbing shared by handlers and middleware:
// JSON encoding, error rendering and request decoding with validation.
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-playground/validator/v10"

	"pams/internal/apperr"
	"pams/internal/utils"
)

const maxBodyBytes = 1 << 20 // 1 MiB

type errorBody struct {
	Error   string            `json:"error"`
	Fields  map[string]string `json:"fields,omitempty"`
	Details map[string]any    `json:"details,omitempty"`
}

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("encode response", "err", err)
	}
}

func NoContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

// Error renders err. *apperr.Error values are sent as-is; anything else is
// logged and reported as a generic 500 so internals never leak.
func Error(w http.ResponseWriter, r *http.Request, err error) {
	if ae, ok := apperr.As(err); ok {
		if ae.Status >= 500 {
			logServerError(r, err)
		}
		JSON(w, ae.Status, errorBody{Error: ae.Message, Fields: ae.Fields, Details: ae.Details})
		return
	}
	logServerError(r, err)
	JSON(w, http.StatusInternalServerError, errorBody{Error: "internal server error"})
}

func logServerError(r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "request failed",
		"err", err, "method", r.Method, "path", r.URL.Path,
		"req_id", middleware.GetReqID(r.Context()))
}

// Normalizer is implemented by request types that clean their fields
// (trim, case-fold) before validation.
type Normalizer interface{ Normalize() }

// Decode reads a single JSON object into dst, rejecting unknown fields and
// oversized bodies, then normalizes and validates it.
func Decode(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return decodeError(err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return apperr.BadRequest("request body must contain a single JSON object")
	}
	if n, ok := dst.(Normalizer); ok {
		n.Normalize()
	}
	return Validate(dst)
}

func decodeError(err error) error {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	var maxErr *http.MaxBytesError
	switch {
	case errors.Is(err, io.EOF):
		return apperr.BadRequest("request body is empty")
	case errors.As(err, &syntaxErr), errors.Is(err, io.ErrUnexpectedEOF):
		return apperr.BadRequest("request body is not valid JSON")
	case errors.As(err, &typeErr):
		return apperr.Invalid(map[string]string{typeErr.Field: "has the wrong type"})
	case errors.As(err, &maxErr):
		return apperr.BadRequest("request body is too large")
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		field := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
		return apperr.Invalid(map[string]string{field: "is not a known field"})
	default:
		return apperr.BadRequest("invalid request body")
	}
}

var validate = newValidator()

func newValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(f reflect.StructField) string {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			return ""
		}
		if name == "" {
			return f.Name
		}
		return name
	})
	must(v.RegisterValidation("currency", func(fl validator.FieldLevel) bool {
		return utils.ValidCurrency(fl.Field().String())
	}))
	must(v.RegisterValidation("iana_tz", func(fl validator.FieldLevel) bool {
		return utils.ValidTimezone(fl.Field().String())
	}))
	must(v.RegisterValidation("slug", func(fl validator.FieldLevel) bool {
		s := fl.Field().String()
		return s != "" && utils.Kebab(s) == s
	}))
	must(v.RegisterValidation("objectid", func(fl validator.FieldLevel) bool {
		s := fl.Field().String()
		if len(s) != 24 {
			return false
		}
		for _, c := range s {
			if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
				return false
			}
		}
		return true
	}))
	return v
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// Validate runs struct validation and converts failures to a 400 with
// per-field messages keyed by JSON path (e.g. "lineItems[0].quantity").
func Validate(v any) error {
	err := validate.Struct(v)
	if err == nil {
		return nil
	}
	var verrs validator.ValidationErrors
	if !errors.As(err, &verrs) {
		return err
	}
	fields := make(map[string]string, len(verrs))
	for _, fe := range verrs {
		ns := fe.Namespace()
		if _, rest, ok := strings.Cut(ns, "."); ok {
			ns = rest
		}
		fields[ns] = message(fe)
	}
	return apperr.Invalid(fields)
}

func message(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "is required"
	case "email":
		return "must be a valid email address"
	case "min":
		if fe.Kind() == reflect.String && fe.Param() == "1" {
			return "must not be empty"
		}
		if fe.Kind() == reflect.String {
			return fmt.Sprintf("must be at least %s characters", fe.Param())
		}
		if fe.Kind() == reflect.Slice {
			return fmt.Sprintf("must have at least %s entries", fe.Param())
		}
		return "must be at least " + fe.Param()
	case "max":
		if fe.Kind() == reflect.String {
			return fmt.Sprintf("must be at most %s characters", fe.Param())
		}
		if fe.Kind() == reflect.Slice {
			return fmt.Sprintf("must have at most %s entries", fe.Param())
		}
		return "must be at most " + fe.Param()
	case "gte":
		return "must be at least " + fe.Param()
	case "lte":
		return "must be at most " + fe.Param()
	case "oneof":
		return "must be one of: " + strings.ReplaceAll(fe.Param(), " ", ", ")
	case "currency":
		return "must be an ISO 4217 currency code such as USD"
	case "iana_tz":
		return "must be an IANA timezone such as Asia/Kolkata"
	case "objectid":
		return "must be a valid id"
	case "slug":
		return "must contain letters or digits (lowercase, words separated by hyphens)"
	case "len":
		return "must be exactly " + fe.Param() + " characters"
	default:
		return "is invalid"
	}
}
