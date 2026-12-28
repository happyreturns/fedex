package models

import (
	"encoding/xml"
	"reflect"
	"strings"
	"testing"
	"time"
)

// sentinels collects every unique credential / PII value placed in an
// envelope so tests can assert none of them survive redaction.
type sentinels []string

func (s *sentinels) add(v string) string {
	*s = append(*s, v)
	return v
}

func (s *sentinels) contact(p string) Contact {
	return Contact{
		PersonName:   s.add(p + "-PERSON"),
		CompanyName:  s.add(p + "-COMPANY"),
		PhoneNumber:  s.add(p + "-PHONE"),
		EmailAddress: s.add(p + "-EMAIL@example.com"),
	}
}

func (s *sentinels) address(p string) Address {
	return Address{
		StreetLines: []string{
			s.add(p + "-STREET1"),
			s.add(p + "-STREET2"),
		},
		City:                s.add(p + "-CITY"),
		StateOrProvinceCode: s.add(p + "-STATE"),
		PostalCode:          s.add(p + "-POSTAL"),
		CountryCode:         "US",
		Residential:         true,
	}
}

func (s *sentinels) shipper(p string) Shipper {
	return Shipper{
		AccountNumber: s.add(p + "-ACCT"),
		Contact:       s.contact(p),
		Address:       s.address(p),
	}
}

func (s *sentinels) request() Request {
	return Request{
		WebAuthenticationDetail: WebAuthenticationDetail{
			UserCredential: UserCredential{
				Key:      s.add("SENTINEL-KEY"),
				Password: s.add("SENTINEL-PASSWORD"),
			},
		},
		ClientDetail: ClientDetail{
			AccountNumber: s.add("SENTINEL-ACCOUNTNUMBER"),
			MeterNumber:   s.add("SENTINEL-METERNUMBER"),
		},
		Version: Version{ServiceID: "ship", Major: 26},
	}
}

func (s *sentinels) requestedShipment() RequestedShipment {
	docContent := "NON_DOCUMENTS"
	return RequestedShipment{
		ShipTimestamp: Timestamp(time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)),
		DropoffType:   "REGULAR_PICKUP",
		ServiceType:   "FEDEX_GROUND",
		PackagingType: "YOUR_PACKAGING",
		Shipper:       s.shipper("SHIPPER"),
		Recipient:     s.shipper("RECIPIENT"),
		ShippingChargesPayment: &Payment{
			PaymentType: "SENDER",
			Payor:       Payor{ResponsibleParty: s.shipper("PAYOR")},
		},
		SpecialServicesRequested: &SpecialServicesRequested{
			EventNotificationDetail: &EventNotificationDetail{
				PersonalMessage: s.add("SENTINEL-PERSONAL-MESSAGE"),
				EventNotifications: []EventNotification{{
					Role: "SHIPPER",
					NotificationDetail: NotificationDetail{
						NotificationType: "EMAIL",
						EmailDetail: EmailDetail{
							EmailAddress: s.add("NOTIFY-EMAIL@example.com"),
							Name:         s.add("NOTIFY-NAME"),
						},
					},
				}},
			},
		},
		CustomsClearanceDetail: &CustomsClearanceDetail{
			Brokers: []Broker{
				{Type: "IMPORT", Broker: s.shipper("BROKER1")},
				{Type: "EXPORT", Broker: s.shipper("BROKER2")},
			},
			ImporterOfRecord: s.shipper("IMPORTER"),
			DutiesPayment: Payment{
				PaymentType: "RECIPIENT",
				Payor:       Payor{ResponsibleParty: s.shipper("DUTIESPAYOR")},
			},
			DocumentContent: &docContent,
			CommercialInvoice: &CommercialInvoice{
				Purpose:        "SOLD",
				OriginatorName: s.add("SENTINEL-ORIGINATOR"),
			},
		},
	}
}

// buildEnvelopes returns a fresh set of envelopes (one per body type) plus the
// sentinel values placed inside them. Every call builds independent data, so
// two calls can be compared with reflect.DeepEqual.
func buildEnvelopes() (map[string]Envelope, []string) {
	var s sentinels
	wrap := func(body interface{}) Envelope {
		return Envelope{
			XMLName:   "soapenv:Envelope",
			Body:      body,
			Soapenv:   "http://schemas.xmlsoap.org/soap/envelope/",
			Namespace: "http://fedex.com/ws/test",
		}
	}

	envs := map[string]Envelope{
		"rate": wrap(RateBody{RateRequest: RateRequest{
			Request:           s.request(),
			RequestedShipment: s.requestedShipment(),
		}}),
		"process_shipment": wrap(ProcessShipmentBody{ProcessShipmentRequest: ProcessShipmentRequest{
			Request:           s.request(),
			RequestedShipment: s.requestedShipment(),
		}}),
		"create_pickup": wrap(CreatePickupBody{CreatePickupRequest: CreatePickupRequest{
			Request: s.request(),
			OriginDetail: OriginDetail{
				PickupLocation: PickupLocation{
					Contact: s.contact("PICKUP"),
					Address: s.address("PICKUP"),
				},
			},
			FreightPickupDetail: FreightPickupDetail{
				ApprovedBy:  s.contact("APPROVEDBY"),
				SubmittedBy: s.contact("SUBMITTEDBY"),
				LineItems: []FreightPickupLineItem{{
					Service:     "INTERNATIONAL_ECONOMY_FREIGHT",
					Destination: s.address("DEST"),
				}},
			},
			CarrierCode: "FDXG",
			Remarks:     s.add("SENTINEL-REMARKS"),
		}}),
		"send_notifications": wrap(SendNotificationsBody{SendNotificationsRequest: SendNotificationsRequest{
			Request:            s.request(),
			TrackingNumber:     "TRACK123",
			SenderEmailAddress: s.add("SENDER-EMAIL@example.com"),
			SenderContactName:  s.add("SENDER-NAME"),
			EventNotificationDetail: EventNotificationDetail{
				PersonalMessage: s.add("SENTINEL-PERSONAL-MESSAGE-2"),
				EventNotifications: []EventNotification{{
					NotificationDetail: NotificationDetail{
						EmailDetail: EmailDetail{
							EmailAddress: s.add("NOTIFY2-EMAIL@example.com"),
							Name:         s.add("NOTIFY2-NAME"),
						},
					},
				}},
			},
		}}),
		"track": wrap(TrackBody{TrackRequest: TrackRequest{
			Request: s.request(),
		}}),
		"upload_images": wrap(UploadImagesBody{UploadImagesRequest: UploadImagesRequest{
			Request: s.request(),
			Images:  []Image{{ID: "IMAGE1", Image: "base64"}},
		}}),
	}
	return envs, s
}

func marshalString(t *testing.T, e Envelope) string {
	t.Helper()
	b, err := xml.Marshal(&e)
	if err != nil {
		t.Fatalf("marshal: %s", err)
	}
	return string(b)
}

func TestEnvelopeRedactedRemovesSensitiveValues(t *testing.T) {
	envs, values := buildEnvelopes()

	for name, env := range envs {
		env := env
		t.Run(name, func(t *testing.T) {
			// sanity: the sentinels for this body really are in the raw XML,
			// so the assertion below is meaningful
			raw := marshalString(t, env)
			if !strings.Contains(raw, "SENTINEL-KEY") {
				t.Fatalf("test setup: raw XML lacks credential sentinel: %s", raw)
			}

			redacted := marshalString(t, env.RedactedCopy())
			for _, v := range values {
				// values of other bodies are legitimately absent from this
				// envelope in the raw XML too; only check ones that were there
				if strings.Contains(raw, v) && strings.Contains(redacted, v) {
					t.Errorf("redacted XML still contains %q:\n%s", v, redacted)
				}
			}
		})
	}
}

func TestEnvelopeRedactedKeepsNonSensitiveFields(t *testing.T) {
	envs, _ := buildEnvelopes()

	redacted := marshalString(t, envs["process_shipment"].RedactedCopy())
	for _, want := range []string{
		"FEDEX_GROUND",
		"<q0:CountryCode>US</q0:CountryCode>",
		"<q0:Residential>",
		"SHIPPER",
		"soapenv:Envelope",
		"<q0:Major>26</q0:Major>",
		"2024-01-02T03:04:05Z",
	} {
		if !strings.Contains(redacted, want) {
			t.Errorf("redacted XML lost non-sensitive %q:\n%s", want, redacted)
		}
	}
}

func TestEnvelopeRedactedDoesNotMutateOriginal(t *testing.T) {
	envs, _ := buildEnvelopes()
	pristine, _ := buildEnvelopes()

	for name, env := range envs {
		before := marshalString(t, env)

		_ = env.RedactedCopy()

		if !reflect.DeepEqual(env, pristine[name]) {
			t.Errorf("%s: original envelope was mutated by Redacted()", name)
		}
		if after := marshalString(t, env); after != before {
			t.Errorf("%s: original XML changed after Redacted():\nbefore: %s\nafter:  %s", name, before, after)
		}
	}
}

// The deep copy must not share pointer/slice reachable memory with the
// original, otherwise redacting the copy would blank the original.
func TestEnvelopeRedactedDeepCopiesReachableData(t *testing.T) {
	envs, _ := buildEnvelopes()
	orig := envs["process_shipment"]
	redacted := orig.RedactedCopy()

	origReq := orig.Body.(ProcessShipmentBody).ProcessShipmentRequest.RequestedShipment
	newReq := redacted.Body.(ProcessShipmentBody).ProcessShipmentRequest.RequestedShipment

	if origReq.ShippingChargesPayment == newReq.ShippingChargesPayment {
		t.Error("ShippingChargesPayment pointer shared with original")
	}
	if origReq.CustomsClearanceDetail == newReq.CustomsClearanceDetail {
		t.Error("CustomsClearanceDetail pointer shared with original")
	}
	if &origReq.CustomsClearanceDetail.Brokers[0] == &newReq.CustomsClearanceDetail.Brokers[0] {
		t.Error("Brokers slice shared with original")
	}
	if origReq.Shipper.Address.StreetLines[0] == "" {
		t.Error("original StreetLines were blanked")
	}
	if got := newReq.Shipper.Address.StreetLines; len(got) != 1 || got[0] != Redacted {
		t.Errorf("redacted StreetLines not replaced by %q: %v", Redacted, got)
	}
	if origReq.CustomsClearanceDetail.Brokers[0].Broker.Contact.PersonName == "" {
		t.Error("original broker contact was blanked")
	}
}

func TestEnvelopeRedactedHandlesNilAndEmptyBodies(t *testing.T) {
	for name, env := range map[string]Envelope{
		"zero":     {},
		"nil body": {Soapenv: "x", Body: nil},
		"nil ptrs": {Body: RateBody{}},
	} {
		env := env
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("Redacted panicked: %v", r)
				}
			}()
			_ = env.RedactedCopy()
		})
	}
}

// Every entry of sensitiveFields must name a settable string or []string
// field of its type, otherwise redactStruct would panic (and the log sites
// would fall back to the placeholder instead of a useful redacted request).
func TestSensitiveFieldsAreValid(t *testing.T) {
	for typ, names := range sensitiveFields {
		typ, names := typ, names
		t.Run(typ.Name(), func(t *testing.T) {
			if typ.Kind() != reflect.Struct {
				t.Fatalf("%s is not a struct", typ)
			}
			if len(names) == 0 {
				t.Fatalf("%s has no sensitive fields", typ)
			}
			for _, name := range names {
				f, ok := typ.FieldByName(name)
				if !ok {
					t.Errorf("%s has no field %q", typ, name)
					continue
				}
				isString := f.Type.Kind() == reflect.String
				isStrings := f.Type.Kind() == reflect.Slice && f.Type.Elem().Kind() == reflect.String
				if !isString && !isStrings {
					t.Errorf("%s.%s is %s, want string or []string", typ, name, f.Type)
				}
			}
		})
	}
}

func TestRedactStruct(t *testing.T) {
	tests := []struct {
		name     string
		original interface{} // pointer to a struct
		redacted interface{}
	}{
		{
			name:     "credentials",
			original: &UserCredential{Key: "k", Password: "p"},
			redacted: &UserCredential{Key: Redacted, Password: Redacted},
		},
		{
			name:     "client detail",
			original: &ClientDetail{AccountNumber: "a", MeterNumber: "m"},
			redacted: &ClientDetail{AccountNumber: Redacted, MeterNumber: Redacted},
		},
		{
			name:     "contact",
			original: &Contact{PersonName: "n", CompanyName: "c", PhoneNumber: "p", EmailAddress: "e"},
			redacted: &Contact{PersonName: Redacted, CompanyName: Redacted, PhoneNumber: Redacted, EmailAddress: Redacted},
		},
		{
			name: "address keeps non-PII fields",
			original: &Address{
				StreetLines: []string{"1 Main St", "Apt 2"}, City: "c", StateOrProvinceCode: "s",
				PostalCode: "z", CountryCode: "US", Residential: true,
			},
			redacted: &Address{
				StreetLines: []string{Redacted}, City: Redacted, StateOrProvinceCode: Redacted,
				PostalCode: Redacted, CountryCode: "US", Residential: true,
			},
		},
		{
			name:     "empty values are left empty",
			original: &Contact{PersonName: "n"},
			redacted: &Contact{PersonName: Redacted},
		},
		{
			name:     "type without sensitive fields is unchanged",
			original: &Version{ServiceID: "ship", Major: 26},
			redacted: &Version{ServiceID: "ship", Major: 26},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			v := reflect.ValueOf(test.original).Elem()

			redactStruct(v)

			if !reflect.DeepEqual(test.redacted, test.original) {
				t.Errorf("got %+v, want %+v", test.original, test.redacted)
			}
		})
	}
}
