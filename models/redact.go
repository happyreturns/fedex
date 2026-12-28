package models

import (
	"fmt"
	"reflect"
)

// Redacted replaces every sensitive value in a log copy of an envelope. It
// mirrors redactinghttp.Redacted in happyreturns/shipping.
const Redacted = "[REDACTED]"

// sensitiveFields is the central list of fields that must never be logged,
// keyed by the struct type that declares them. It plays the role of
// encryptedCredFields in happyreturns/shipping (encryption/encryption.go):
// to protect a new field, add it here. Because redaction is applied to every
// value of the listed types found anywhere in an envelope, request bodies and
// nested structs added later are covered automatically.
//
// Field names are checked against the types by TestSensitiveFieldsAreValid;
// a name that does not resolve panics at redaction time, which the log sites
// turn into the Redacted placeholder rather than a raw request.
var sensitiveFields = map[reflect.Type][]string{
	reflect.TypeOf(UserCredential{}):           {"Key", "Password"},
	reflect.TypeOf(ClientDetail{}):             {"AccountNumber", "MeterNumber"},
	reflect.TypeOf(Shipper{}):                  {"AccountNumber"}, // Contact and Address are redacted by their own types
	reflect.TypeOf(Contact{}):                  {"PersonName", "CompanyName", "PhoneNumber", "EmailAddress"},
	reflect.TypeOf(Address{}):                  {"StreetLines", "City", "StateOrProvinceCode", "PostalCode"}, // CountryCode and Residential are kept: useful for debugging, not PII
	reflect.TypeOf(EmailDetail{}):              {"EmailAddress", "Name"},
	reflect.TypeOf(SendNotificationsRequest{}): {"SenderEmailAddress", "SenderContactName"},
	reflect.TypeOf(EventNotificationDetail{}):  {"PersonalMessage"},
	reflect.TypeOf(CommercialInvoice{}):        {"OriginatorName"},
	reflect.TypeOf(CreatePickupRequest{}):      {"Remarks"},
}

// RedactedCopy returns a deep copy of the envelope with credentials, account
// identifiers and contact PII replaced by Redacted, suitable for logging. The receiver
// (and anything reachable from it through pointers, slices, maps or
// interfaces) is never modified, so the original request and the XML sent to
// FedEx are unaffected.
//
// Redaction is type driven (see sensitiveFields) rather than per-body, so new
// request bodies are covered automatically.
func (e Envelope) RedactedCopy() Envelope {
	out := redactClone(reflect.ValueOf(e)).Interface().(Envelope)
	return out
}

// redactClone returns a deep copy of src with redaction applied.
func redactClone(src reflect.Value) reflect.Value {
	dst := reflect.New(src.Type()).Elem()
	cloneInto(dst, src)
	return dst
}

// cloneInto deep-copies src into the settable value dst, redacting sensitive
// struct types on the way.
func cloneInto(dst, src reflect.Value) {
	switch src.Kind() {
	case reflect.Ptr:
		if src.IsNil() {
			return
		}
		n := reflect.New(src.Type().Elem())
		cloneInto(n.Elem(), src.Elem())
		dst.Set(n)

	case reflect.Interface:
		if src.IsNil() {
			return
		}
		// The dynamic value is not addressable, so copy it into a new
		// addressable value of its concrete type before recursing.
		inner := reflect.New(src.Elem().Type()).Elem()
		cloneInto(inner, src.Elem())
		dst.Set(inner)

	case reflect.Slice:
		if src.IsNil() {
			return
		}
		n := reflect.MakeSlice(src.Type(), src.Len(), src.Len())
		for i := 0; i < src.Len(); i++ {
			cloneInto(n.Index(i), src.Index(i))
		}
		dst.Set(n)

	case reflect.Array:
		for i := 0; i < src.Len(); i++ {
			cloneInto(dst.Index(i), src.Index(i))
		}

	case reflect.Map:
		if src.IsNil() {
			return
		}
		n := reflect.MakeMapWithSize(src.Type(), src.Len())
		iter := src.MapRange()
		for iter.Next() {
			v := reflect.New(src.Type().Elem()).Elem()
			cloneInto(v, iter.Value())
			n.SetMapIndex(iter.Key(), v)
		}
		dst.Set(n)

	case reflect.Struct:
		// Copy by value first so unexported fields (e.g. time.Time internals)
		// are preserved, then deep-copy the exported fields over the top.
		dst.Set(src)
		for i := 0; i < src.NumField(); i++ {
			if dst.Field(i).CanSet() {
				cloneInto(dst.Field(i), src.Field(i))
			}
		}
		redactStruct(dst)

	default:
		dst.Set(src)
	}
}

// redactStruct replaces the sensitive fields of v listed in sensitiveFields.
// v must be an addressable struct value that is already a private copy. Zero
// values are left as they are, so an absent field stays absent.
func redactStruct(v reflect.Value) {
	for _, name := range sensitiveFields[v.Type()] {
		f := v.FieldByName(name)
		if !f.IsValid() || !f.CanSet() {
			panic(fmt.Sprintf("models: sensitive field %s.%s is not a settable field", v.Type(), name))
		}
		if f.IsZero() {
			continue
		}
		switch {
		case f.Kind() == reflect.String:
			f.SetString(Redacted)
		case f.Kind() == reflect.Slice && f.Type().Elem().Kind() == reflect.String:
			f.Set(reflect.ValueOf([]string{Redacted}).Convert(f.Type()))
		default:
			f.Set(reflect.Zero(f.Type()))
		}
	}
}
