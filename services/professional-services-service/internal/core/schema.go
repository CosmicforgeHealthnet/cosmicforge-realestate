package core

import (
	"encoding/json"
	"math/big"
	"net/mail"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Date is a calendar date (YYYY-MM-DD).
type Date = string

var (
	idType   = typeOf[ids.ID]()
	timeType = typeOf[time.Time]()
	rawType  = typeOf[json.RawMessage]()
)

// formats are the named string formats of `schema:"format=..."` tags; the
// same table validates requests and documents the contract.
var formats = map[string]string{
	"currency": `^[A-Z]{3}$`, "country": `^[A-Z]{2}$`, "region": `^[A-Z]{2}(-[A-Z0-9]{1,3})?$`, "language": `^[a-z]{2}(-[A-Z]{2})?$`,
	"decimal": `^-?[0-9]{1,15}(\.[0-9]{1,6})?$`, "code": `^[A-Z][A-Z0-9_]{1,59}$`, "date": `^[0-9]{4}-[0-9]{2}-[0-9]{2}$`,
	"sha256": `^[a-f0-9]{64}$`, "timezone": `^[A-Za-z0-9_+/-]{1,64}$`, "email": `^[^@\s]{1,64}@[^@\s]{1,189}$`, "otp": `^[0-9]{6}$`, "clock": `^([01][0-9]|2[0-3]):[0-5][0-9]$`,
}

var compiled = func() map[string]*regexp.Regexp {
	m := map[string]*regexp.Regexp{}
	for k, v := range formats {
		m[k] = regexp.MustCompile(v)
	}
	return m
}()

// Format reports whether s has the named format.
func Format(name, s string) bool {
	if !compiled[name].MatchString(s) {
		return false
	}
	switch name {
	case "currency":
		_, err := money.ParseCurrency(s)
		return err == nil
	case "date":
		_, err := time.Parse(time.DateOnly, s)
		return err == nil
	case "timezone":
		_, err := time.LoadLocation(s)
		return err == nil && s != "Local"
	case "email":
		a, err := mail.ParseAddress(s)
		return err == nil && a.Address == s
	}
	return true
}

type rules struct {
	required        bool
	enum            []string
	format          string
	min, max, items *int64
}

func rulesOf(f reflect.StructField) rules {
	var r rules
	for _, part := range strings.Split(f.Tag.Get("schema"), ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		n, _ := strconv.ParseInt(v, 10, 64)
		switch k {
		case "required":
			r.required = true
		case "enum":
			r.enum = strings.Split(v, "|")
		case "format":
			r.format = v
		case "min":
			r.min = &n
		case "max":
			r.max = &n
		case "items":
			r.items = &n
		}
	}
	return r
}

func fieldName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	return name
}

// Validate checks v against its schema tags.
func Validate(v any) error {
	var d []apperrors.Detail
	validate(reflect.ValueOf(v), "", &d)
	if len(d) == 0 {
		return nil
	}
	if len(d) > 20 {
		d = d[:20]
	}
	return apperrors.InvalidRequest("Some fields are missing or invalid.", d...)
}

func validate(v reflect.Value, at string, out *[]apperrors.Detail) {
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return
		}
		v = v.Elem()
	}
	if v.Type() == idType || v.Type() == timeType || v.Type() == rawType {
		return
	}
	switch v.Kind() {
	case reflect.Slice:
		if v.Len() > 2000 {
			*out = append(*out, apperrors.Detail{Field: at, Code: "TOO_MANY_ITEMS", Message: "Too many items."})
			return
		}
		for i := range v.Len() {
			validate(v.Index(i), at+"["+strconv.Itoa(i)+"]", out)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if f.Anonymous {
				validate(v.Field(i), at, out)
				continue
			}
			name := fieldName(f)
			if !f.IsExported() || name == "" || name == "-" {
				continue
			}
			if at != "" {
				name = at + "." + name
			}
			check(v.Field(i), rulesOf(f), name, out)
			validate(v.Field(i), name, out)
		}
	}
}

func check(v reflect.Value, r rules, name string, out *[]apperrors.Detail) {
	add := func(code, msg string) {
		*out = append(*out, apperrors.Detail{Field: name, Code: code, Message: msg})
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			if r.required {
				add("REQUIRED", "This field is required.")
			}
			return
		}
		v = v.Elem()
	} else if v.IsZero() || v.Kind() == reflect.Slice && v.Len() == 0 {
		// A zero integer is a value, not an omission.
		if v.Kind() != reflect.Int64 && v.Kind() != reflect.Int {
			if r.required && v.Kind() != reflect.Bool {
				add("REQUIRED", "This field is required.")
			}
			return
		}
	}
	one := func(s string) {
		n := int64(len([]rune(s)))
		switch {
		case strings.ContainsRune(s, 0):
			add("INVALID", "Control characters are not allowed.")
		case r.enum != nil && !slices.Contains(r.enum, s):
			add("INVALID_VALUE", "Use one of: "+strings.Join(r.enum, ", ")+".")
		case r.format != "" && !Format(r.format, s):
			add("INVALID_FORMAT", "Use the "+r.format+" format.")
		case r.min != nil && n < *r.min:
			add("TOO_SHORT", "Too short.")
		case r.max != nil && n > *r.max, r.max == nil && n > 4000:
			add("TOO_LONG", "Too long.")
		}
	}
	switch v.Kind() {
	case reflect.String:
		one(v.String())
	case reflect.Int, reflect.Int64:
		if r.min != nil && v.Int() < *r.min || r.max != nil && v.Int() > *r.max || v.Int() > 9_000_000_000_000_000 {
			add("OUT_OF_RANGE", "Out of range.")
		}
	case reflect.Slice:
		limit := int64(200)
		if r.items != nil {
			limit = *r.items
		}
		if int64(v.Len()) > limit {
			add("TOO_MANY_ITEMS", "Too many items.")
			return
		}
		if v.Type().Elem().Kind() == reflect.String {
			for i := range v.Len() {
				one(v.Index(i).String())
			}
		}
	}
}

// Schema is the JSON Schema of t, from the same tags Validate enforces.
func Schema(t reflect.Type) map[string]any { return schema(t, 0) }

func schema(t reflect.Type, depth int) map[string]any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t {
	case idType:
		return map[string]any{"type": "string", "format": "uuid"}
	case timeType:
		return map[string]any{"type": "string", "format": "date-time"}
	case rawType:
		return map[string]any{}
	}
	if depth > 8 {
		return map[string]any{}
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int32, reflect.Int64:
		return map[string]any{"type": "integer"}
	case reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice:
		return map[string]any{"type": "array", "items": schema(t.Elem(), depth+1)}
	case reflect.Struct:
		props, required := map[string]any{}, []string{}
		var walk func(reflect.Type)
		walk = func(t reflect.Type) {
			for i := range t.NumField() {
				f := t.Field(i)
				if f.Anonymous {
					walk(f.Type)
					continue
				}
				name := fieldName(f)
				if !f.IsExported() || name == "" || name == "-" {
					continue
				}
				r, s := rulesOf(f), schema(f.Type, depth+1)
				if r.required {
					required = append(required, name)
				}
				rule := s
				if s["type"] == "array" {
					if r.items != nil {
						s["maxItems"] = *r.items
					}
					rule, _ = s["items"].(map[string]any)
				}
				if r.enum != nil {
					rule["enum"] = r.enum
				}
				if r.format != "" {
					rule["pattern"] = formats[r.format]
				}
				lo, hi := "minLength", "maxLength"
				if rule["type"] == "integer" {
					lo, hi = "minimum", "maximum"
				}
				if r.min != nil {
					rule[lo] = *r.min
				}
				if r.max != nil {
					rule[hi] = *r.max
				}
				if f.Type.Kind() == reflect.Pointer && s["type"] != nil && r.enum == nil {
					s["nullable"] = true
				}
				props[name] = s
			}
		}
		walk(t)
		out := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			out["required"] = required
		}
		return out
	}
	return map[string]any{"type": "object"}
}

// Rat parses a controlled decimal exactly.
func Rat(s string) (*big.Rat, error) {
	r, ok := new(big.Rat).SetString(s)
	if !Format("decimal", s) || !ok {
		return nil, Bad("INVALID_QUANTITY", "%q is not a decimal quantity.", s)
	}
	return r, nil
}

// Round converts an exact amount to minor units, half away from zero.
func Round(r *big.Rat) (int64, error) {
	num, den := new(big.Int).Abs(r.Num()), r.Denom()
	q, m := new(big.Int).QuoRem(num, den, new(big.Int))
	if m.Lsh(m, 1).Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() || q.Int64() > 9_000_000_000_000_000 {
		return 0, Bad("AMOUNT_OUT_OF_RANGE", "The amount is out of range.")
	}
	n := q.Int64()
	if r.Sign() < 0 {
		n = -n
	}
	return n, nil
}

// BPS returns amount × basis points / 10000, rounded half away from zero.
func BPS(amount, bps int64) (int64, error) {
	return Round(new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(amount), big.NewInt(bps)), big.NewInt(10000)))
}

// Whole is n as an exact number.
func Whole(n int64) *big.Rat { return new(big.Rat).SetInt64(n) }

// Day parses a validated optional date.
func Day(d Date) *time.Time {
	t, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		return nil
	}
	return &t
}
