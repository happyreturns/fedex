package redact

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestXML(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		secrets []string
		keep    []string
		want    string
	}{
		{
			name: "prefixed credential elements",
			body: `<q0:WebAuthenticationDetail><q0:UserCredential><q0:Key>key-secret</q0:Key><q0:Password>pw-secret</q0:Password></q0:UserCredential></q0:WebAuthenticationDetail>` +
				`<q0:ClientDetail><q0:AccountNumber>acct-secret</q0:AccountNumber><q0:MeterNumber>meter-secret</q0:MeterNumber></q0:ClientDetail>` +
				`<q0:Version><q0:ServiceId>ship</q0:ServiceId></q0:Version>`,
			secrets: []string{"key-secret", "pw-secret", "acct-secret", "meter-secret"},
			keep:    []string{"<q0:Key>" + Redacted + "</q0:Key>", "<q0:ServiceId>ship</q0:ServiceId>"},
		},
		{
			name:    "account number of the payor",
			body:    `<q0:Payor><q0:ResponsibleParty><q0:AccountNumber>payor-acct-secret</q0:AccountNumber></q0:ResponsibleParty></q0:Payor>`,
			secrets: []string{"payor-acct-secret"},
		},
		{
			name: "contact fields keep the rest of the address",
			body: `<q0:Shipper><q0:Contact><q0:PersonName>Jane Secret</q0:PersonName><q0:CompanyName>Secret Co</q0:CompanyName>` +
				`<q0:PhoneNumber>3105550100</q0:PhoneNumber><q0:EMailAddress>jane@secret.test</q0:EMailAddress></q0:Contact>` +
				`<q0:Address><q0:StreetLines>1 Secret St</q0:StreetLines><q0:StreetLines>Apt 2 Secret</q0:StreetLines>` +
				`<q0:City>Santa Monica</q0:City><q0:StateOrProvinceCode>CA</q0:StateOrProvinceCode>` +
				`<q0:PostalCode>90404</q0:PostalCode><q0:CountryCode>US</q0:CountryCode></q0:Address></q0:Shipper>`,
			secrets: []string{"Jane Secret", "Secret Co", "3105550100", "jane@secret.test", "1 Secret St", "Apt 2 Secret"},
			keep:    []string{"Santa Monica", "<q0:StateOrProvinceCode>CA<", "90404", "<q0:CountryCode>US<"},
		},
		{
			name: "notification and invoice fields",
			body: `<q0:EmailDetail><q0:EmailAddress>notify@secret.test</q0:EmailAddress></q0:EmailDetail>` +
				`<q0:SenderEMailAddress>sender@secret.test</q0:SenderEMailAddress><q0:SenderContactName>Sender Secret</q0:SenderContactName>` +
				`<q0:OriginatorName>Originator Secret</q0:OriginatorName>`,
			secrets: []string{"notify@secret.test", "sender@secret.test", "Sender Secret", "Originator Secret"},
		},
		{
			name: "unprefixed reply elements",
			body: `<Shipper><Contact><PersonName>Reply Secret</PersonName><PhoneNumber>9015550100</PhoneNumber></Contact>` +
				`<Address><StreetLines>9 Reply Secret Rd</StreetLines><City>Memphis</City></Address></Shipper>` +
				`<DeliverySignatureName>Signer Secret</DeliverySignatureName>`,
			secrets: []string{"Reply Secret", "9015550100", "9 Reply Secret Rd", "Signer Secret"},
			keep:    []string{"Memphis"},
		},
		{
			name:    "other namespace prefix and attributes",
			body:    `<v26:Key xmlns:v26="http://fedex.com/ws/ship/v26">attr-key-secret</v26:Key><ns:Password type="x">attr-pw-secret</ns:Password>`,
			secrets: []string{"attr-key-secret", "attr-pw-secret"},
			keep:    []string{`xmlns:v26="http://fedex.com/ws/ship/v26"`, `type="x"`},
		},
		{
			name:    "multi-line value",
			body:    "<q0:StreetLines>line one secret\nline two secret</q0:StreetLines>",
			secrets: []string{"line one secret", "line two secret"},
		},
		{
			name: "look-alike elements are kept",
			body: `<q0:TrackingNumber>794601234567</q0:TrackingNumber><q0:PackagingType>YOUR_PACKAGING</q0:PackagingType>` +
				`<q0:Name>commodity name</q0:Name><q0:KeyType>visible-key-type</q0:KeyType><q0:CustomerReferenceType>CUSTOMER_REFERENCE</q0:CustomerReferenceType>`,
			want: `<q0:TrackingNumber>794601234567</q0:TrackingNumber><q0:PackagingType>YOUR_PACKAGING</q0:PackagingType>` +
				`<q0:Name>commodity name</q0:Name><q0:KeyType>visible-key-type</q0:KeyType><q0:CustomerReferenceType>CUSTOMER_REFERENCE</q0:CustomerReferenceType>`,
		},
		{
			name: "empty elements stay empty",
			body: `<q0:PhoneNumber></q0:PhoneNumber><q0:Key></q0:Key>`,
			want: `<q0:PhoneNumber></q0:PhoneNumber><q0:Key></q0:Key>`,
		},
		{
			name: "non-xml text is unchanged",
			body: `Post "https://ws.fedex.com:443/web-services/ship/v26": dial tcp: connection refused`,
			want: `Post "https://ws.fedex.com:443/web-services/ship/v26": dial tcp: connection refused`,
		},
		{
			name: "payload cut off inside a sensitive element",
			body: `<Reply><City>Memphis</City><Contact><PersonName>Jane Sec`,
			want: `<Reply><City>Memphis</City><Contact><PersonName>` + Redacted,
		},
		{
			name: "payload cut off inside a visible element",
			body: `<Reply><PersonName>Jane Secret</PersonName><City>Memp`,
			want: `<Reply><PersonName>` + Redacted + `</PersonName><City>Memp`,
		},
		{name: "empty input", body: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := XML(tt.body)
			if tt.want != "" || tt.body == "" {
				assert.Equal(t, tt.want, out)
			}
			for _, s := range tt.secrets {
				assert.NotContains(t, out, s)
			}
			for _, k := range tt.keep {
				assert.Contains(t, out, k)
			}
			if len(tt.secrets) > 0 {
				assert.Contains(t, out, Redacted)
			}
		})
	}
}

func TestXML_EveryListedElementIsRedacted(t *testing.T) {
	for _, list := range [][]string{credentialElements, contactElements} {
		for _, name := range list {
			t.Run(name, func(t *testing.T) {
				out := XML("<q0:" + name + ">sensitive-value</q0:" + name + ">")
				assert.Equal(t, "<q0:"+name+">"+Redacted+"</q0:"+name+">", out)
			})
		}
	}
}

func TestValues(t *testing.T) {
	t.Run("replaces every occurrence of each secret", func(t *testing.T) {
		out := Values("fault: key-secret rejected for acct-secret (key-secret)", "key-secret", "acct-secret")
		assert.Equal(t, "fault: "+Redacted+" rejected for "+Redacted+" ("+Redacted+")", out)
	})

	t.Run("empty secrets are skipped", func(t *testing.T) {
		assert.Equal(t, "unchanged text", Values("unchanged text", "", ""))
	})

	t.Run("no secrets", func(t *testing.T) {
		assert.Equal(t, "unchanged text", Values("unchanged text"))
	})
}
