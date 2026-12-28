package models

import "reflect"

// Redacted returns a deep copy of the envelope with credentials, account
// identifiers and contact PII blanked, suitable for logging. The receiver
// (and anything reachable from it through pointers, slices, maps or
// interfaces) is never modified, so the original request and the XML sent to
// FedEx are unaffected.
//
// Redaction is type driven rather than per-body: every UserCredential,
// ClientDetail, Shipper, Contact, Address, EmailDetail, etc. found anywhere
// in the envelope is blanked, so new request bodies and new nested fields of
// those types are covered automatically.
func (e Envelope) Redacted() Envelope {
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

// redactStruct blanks sensitive fields of known struct types. v must be an
// addressable struct value that is already a private copy.
func redactStruct(v reflect.Value) {
	switch s := v.Addr().Interface().(type) {
	case *UserCredential:
		s.Key = ""
		s.Password = ""
	case *ClientDetail:
		s.AccountNumber = ""
		s.MeterNumber = ""
	case *Shipper:
		// Contact and Address are redacted by their own types.
		s.AccountNumber = ""
	case *Contact:
		s.PersonName = ""
		s.CompanyName = ""
		s.PhoneNumber = ""
		s.EmailAddress = ""
	case *Address:
		// Keep CountryCode and Residential: useful for debugging, not PII.
		s.StreetLines = nil
		s.City = ""
		s.StateOrProvinceCode = ""
		s.PostalCode = ""
	case *EmailDetail:
		s.EmailAddress = ""
		s.Name = ""
	case *SendNotificationsRequest:
		s.SenderEmailAddress = ""
		s.SenderContactName = ""
	case *EventNotificationDetail:
		s.PersonalMessage = ""
	case *CommercialInvoice:
		s.OriginatorName = ""
	case *CreatePickupRequest:
		s.Remarks = ""
	}
}
