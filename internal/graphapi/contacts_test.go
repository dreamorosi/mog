package graphapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

const contactFullJSON = `{"id":"c1","displayName":"Ann","givenName":"Ann","surname":"Lee","middleName":"M","nickName":"Annie",
"emailAddresses":[{"name":"Ann","address":"ann@example.com"},{"name":"NoAddr"},{"address":"a2@example.com"}],
"businessPhones":["+1 555"],"homePhones":[],"mobilePhone":"+1 666","imAddresses":["sip:ann"],
"companyName":"Co","jobTitle":"Dev","department":"Eng","officeLocation":"B1","profession":"P","manager":"Bob","assistantName":"Al",
"birthday":"1990-05-15T11:59:00Z","personalNotes":"notes","spouseName":"S","children":["K"],"categories":["Red"],
"businessHomePage":"https://x","businessAddress":{"street":"1 Main","city":"Town","state":"ST","postalCode":"123","countryOrRegion":"US"},
"homeAddress":{},"otherAddress":{"street":"","city":null},
"createdDateTime":"2026-08-17T10:00:00.1234567Z","lastModifiedDateTime":"2026-08-17T10:01:00Z","changeKey":"ck"}`

var contactFullWant = Contact{
	ID: "c1", DisplayName: "Ann", FirstName: "Ann", LastName: "Lee", MiddleName: "M", NickName: "Annie",
	Emails:         []string{"ann@example.com", "a2@example.com"},
	BusinessPhones: []string{"+1 555"}, HomePhones: []string{}, MobilePhone: "+1 666", ImAddresses: []string{"sip:ann"},
	Company: "Co", JobTitle: "Dev", Department: "Eng", OfficeLocation: "B1", Profession: "P", Manager: "Bob", AssistantName: "Al",
	Birthday: "1990-05-15", PersonalNotes: "notes", SpouseName: "S", Children: []string{"K"}, Categories: []string{"Red"},
	BusinessHomePage: "https://x",
	BusinessAddress:  &Address{Street: "1 Main", City: "Town", State: "ST", PostalCode: "123", CountryOrRegion: "US"},
	CreatedAt:        "2026-08-17T10:00:00Z", ModifiedAt: "2026-08-17T10:01:00Z", ChangeKey: "ck",
}

const contactSelectQuery = "id,displayName,givenName,surname,middleName,nickName,emailAddresses,businessPhones,homePhones,mobilePhone,imAddresses," +
	"companyName,jobTitle,department,officeLocation,profession,manager,assistantName,birthday,personalNotes,spouseName,children,categories," +
	"businessHomePage,businessAddress,homeAddress,otherAddress,createdDateTime,lastModifiedDateTime,changeKey"

// contactRequest is what the fake transport saw of one request.
type contactRequest struct {
	method string
	path   string
	query  url.Values
	header http.Header
	body   []byte
}

// contactRecorder answers every request with response and records it.
func contactRecorder(t *testing.T, status int, response string) (*Client, *[]contactRequest) {
	t.Helper()
	var seen []contactRequest
	client := testGraphClient(t, func(req *http.Request) *http.Response {
		var body []byte
		if req.Body != nil {
			body, _ = io.ReadAll(req.Body)
		}
		seen = append(seen, contactRequest{req.Method, req.URL.Path, req.URL.Query(), req.Header, body})
		if status == http.StatusNoContent {
			return &http.Response{StatusCode: status, Header: http.Header{}, Body: http.NoBody, Request: req}
		}
		return graphJSONResponse(req, response)
	})
	return client, &seen
}

func contactOneRequest(t *testing.T, seen []contactRequest) contactRequest {
	t.Helper()
	if len(seen) != 1 {
		t.Fatalf("Graph requests = %d, want 1", len(seen))
	}
	return seen[0]
}

func contactAssertBody(t *testing.T, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("request body %q is not JSON: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("want body is not JSON: %v", err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("request body = %s\nwant %s", got, want)
	}
}

func TestListContactsSendsQueryAndMapsContacts(t *testing.T) {
	client, seen := contactRecorder(t, http.StatusOK, `{"value":[`+contactFullJSON+`,{"id":"c2"}]}`)
	contacts, err := client.ListContacts(context.Background(), "", 10, 5, "displayName")
	if err != nil {
		t.Fatalf("ListContacts: %v", err)
	}
	req := contactOneRequest(t, *seen)
	if req.method != http.MethodGet || req.path != "/v1.0/me/contacts" {
		t.Errorf("request = %s %s, want GET /v1.0/me/contacts", req.method, req.path)
	}
	assertExactQuery(t, req.query, url.Values{
		"$top": {"10"}, "$skip": {"5"}, "$orderby": {"displayName"}, "$select": {contactSelectQuery},
	})
	want := []Contact{contactFullWant, {ID: "c2"}}
	if !reflect.DeepEqual(contacts, want) {
		t.Errorf("contacts = %#v\nwant %#v", contacts, want)
	}
}

func TestListContactsInAnotherMailboxDefaultsTopAndOmitsSkip(t *testing.T) {
	client, seen := contactRecorder(t, http.StatusOK, `{"value":[]}`)
	contacts, err := client.ListContacts(context.Background(), "team@example.com", 0, 0, "")
	if err != nil {
		t.Fatalf("ListContacts: %v", err)
	}
	if len(contacts) != 0 {
		t.Errorf("contacts = %#v, want none", contacts)
	}
	req := contactOneRequest(t, *seen)
	if req.path != "/v1.0/users/team@example.com/contacts" {
		t.Errorf("request path = %q, want the target mailbox", req.path)
	}
	assertExactQuery(t, req.query, url.Values{"$top": {"25"}, "$select": {contactSelectQuery}})
}

func TestListContactsRejectsUnknownOrderBy(t *testing.T) {
	client, seen := contactRecorder(t, http.StatusOK, `{"value":[]}`)
	_, err := client.ListContacts(context.Background(), "", 10, 0, "birthday")
	if err == nil || !strings.Contains(err.Error(), `invalid orderBy value: "birthday"`) {
		t.Fatalf("ListContacts error = %v, want invalid orderBy", err)
	}
	if len(*seen) != 0 {
		t.Errorf("Graph requests = %d, want 0", len(*seen))
	}
}

func TestListContactsWrapsGraphError(t *testing.T) {
	client := testGraphClient(t, func(req *http.Request) *http.Response {
		return replyDraftErrorResponse(req, http.StatusForbidden, "ErrorAccessDenied", "Access is denied.")
	})
	_, err := client.ListContacts(context.Background(), "", 10, 0, "")
	if err == nil || err.Error() != "listing contacts: Access is denied." {
		t.Fatalf("ListContacts error = %v", err)
	}
	if code, status := ErrorMetadata(err); code != "ErrorAccessDenied" || status != http.StatusForbidden {
		t.Errorf("ErrorMetadata = (%q, %d)", code, status)
	}
}

func TestGetContactEscapesIDAndMapsTimes(t *testing.T) {
	client, seen := contactRecorder(t, http.StatusOK, `{"id":"c2","birthday":"1990-05-15T23:00:00-08:00",
		"createdDateTime":"2026-08-17T10:00:00+02:00","lastModifiedDateTime":null,"emailAddresses":[],"homeAddress":{"city":"Oslo"}}`)
	contact, err := client.GetContact(context.Background(), "team@example.com", "id+/=")
	if err != nil {
		t.Fatalf("GetContact: %v", err)
	}
	req := contactOneRequest(t, *seen)
	if req.method != http.MethodGet || req.path != "/v1.0/users/team@example.com/contacts/id+/=" {
		t.Errorf("request = %s %s", req.method, req.path)
	}
	want := Contact{
		ID: "c2", Birthday: "1990-05-15", CreatedAt: "2026-08-17T10:00:00+02:00",
		HomeAddress: &Address{City: "Oslo"},
	}
	if !reflect.DeepEqual(*contact, want) {
		t.Errorf("contact = %#v\nwant %#v", *contact, want)
	}
}

func TestGetContactEscapesPathSegments(t *testing.T) {
	var rawPath string
	client := testGraphClient(t, func(req *http.Request) *http.Response {
		rawPath = req.URL.EscapedPath()
		return graphJSONResponse(req, `{"id":"c1"}`)
	})
	if _, err := client.GetContact(context.Background(), "team@example.com", "id+/="); err != nil {
		t.Fatalf("GetContact: %v", err)
	}
	if want := "/v1.0/users/team%40example.com/contacts/id%2B%2F%3D"; rawPath != want {
		t.Errorf("escaped path = %q, want %q", rawPath, want)
	}
}

func TestGetContactRejectsUnparseableTime(t *testing.T) {
	client, _ := contactRecorder(t, http.StatusOK, `{"id":"c1","birthday":"15 May 1990"}`)
	_, err := client.GetContact(context.Background(), "", "c1")
	if err == nil || !strings.HasPrefix(err.Error(), "getting contact: ") {
		t.Fatalf("GetContact error = %v, want a decoding failure", err)
	}
}

func TestGetContactEmptyResponse(t *testing.T) {
	client := testGraphClient(t, graphEmptyResponse)
	_, err := client.GetContact(context.Background(), "", "c1")
	if !errors.Is(err, errNilResponse) {
		t.Fatalf("GetContact error = %v, want errNilResponse", err)
	}
}

func TestSearchContactsSendsPrefixFilter(t *testing.T) {
	client, seen := contactRecorder(t, http.StatusOK, `{"value":[`+contactFullJSON+`]}`)
	contacts, err := client.SearchContacts(context.Background(), "", "ann o@x.y-z_", 3)
	if err != nil {
		t.Fatalf("SearchContacts: %v", err)
	}
	req := contactOneRequest(t, *seen)
	if req.method != http.MethodGet || req.path != "/v1.0/me/contacts" {
		t.Errorf("request = %s %s", req.method, req.path)
	}
	assertExactQuery(t, req.query, url.Values{
		"$top":    {"3"},
		"$filter": {"startswith(displayName,'ann o@x.y-z_') or startswith(givenName,'ann o@x.y-z_') or startswith(surname,'ann o@x.y-z_')"},
		"$select": {contactSelectQuery},
	})
	if !reflect.DeepEqual(contacts, []Contact{contactFullWant}) {
		t.Errorf("contacts = %#v", contacts)
	}
}

func TestSearchContactsRejectsUnsafeQuery(t *testing.T) {
	client, seen := contactRecorder(t, http.StatusOK, `{"value":[]}`)
	if _, err := client.SearchContacts(context.Background(), "", "a') or true", 3); err == nil {
		t.Fatal("SearchContacts: want an error")
	}
	if len(*seen) != 0 {
		t.Errorf("Graph requests = %d, want 0", len(*seen))
	}
}

func TestCreateContactSendsSetFields(t *testing.T) {
	cases := []struct {
		name string
		in   ContactCreateInput
		want string
	}{
		{
			name: "every field",
			in: ContactCreateInput{
				FirstName: "A", LastName: "B", Emails: []string{"a@x.com", "", "b@x.com"},
				BusinessPhone: "1", HomePhone: "2", MobilePhone: "3",
				Company: "C", JobTitle: "J", Department: "D", Birthday: "1990-05-15", PersonalNotes: "N<&>",
				Manager: "M", MiddleName: "Mi", NickName: "Ni", Categories: []string{"Red"},
				Address: &Address{Street: "S", City: "C"}, AddressType: "home",
			},
			want: `{"@odata.type":"#microsoft.graph.contact","categories":["Red"],"birthday":"1990-05-15T00:00:00Z",
				"businessPhones":["1"],"companyName":"C","department":"D",
				"emailAddresses":[{"address":"a@x.com"},{"address":"b@x.com"}],"givenName":"A",
				"homeAddress":{"city":"C","street":"S"},"homePhones":["2"],"jobTitle":"J","manager":"M",
				"middleName":"Mi","mobilePhone":"3","nickName":"Ni","personalNotes":"N<&>","surname":"B"}`,
		},
		{
			name: "first name only",
			in:   ContactCreateInput{FirstName: "A"},
			want: `{"@odata.type":"#microsoft.graph.contact","givenName":"A"}`,
		},
		{
			name: "blank emails and an empty address",
			in:   ContactCreateInput{Emails: []string{""}, Address: &Address{}},
			want: `{"@odata.type":"#microsoft.graph.contact","businessAddress":{},"emailAddresses":[]}`,
		},
		{
			name: "other address",
			in:   ContactCreateInput{Address: &Address{CountryOrRegion: "NO"}, AddressType: "other"},
			want: `{"@odata.type":"#microsoft.graph.contact","otherAddress":{"countryOrRegion":"NO"}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, seen := contactRecorder(t, http.StatusCreated, contactFullJSON)
			contact, err := client.CreateContact(context.Background(), "", &tc.in)
			if err != nil {
				t.Fatalf("CreateContact: %v", err)
			}
			req := contactOneRequest(t, *seen)
			if req.method != http.MethodPost || req.path != "/v1.0/me/contacts" {
				t.Errorf("request = %s %s, want POST /v1.0/me/contacts", req.method, req.path)
			}
			if got := req.header.Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q", got)
			}
			contactAssertBody(t, req.body, tc.want)
			if !reflect.DeepEqual(*contact, contactFullWant) {
				t.Errorf("contact = %#v", *contact)
			}
		})
	}
}

func TestCreateContactInAnotherMailbox(t *testing.T) {
	client, seen := contactRecorder(t, http.StatusCreated, `{"id":"c1"}`)
	if _, err := client.CreateContact(context.Background(), "team@example.com", &ContactCreateInput{FirstName: "A"}); err != nil {
		t.Fatalf("CreateContact: %v", err)
	}
	if req := contactOneRequest(t, *seen); req.path != "/v1.0/users/team@example.com/contacts" {
		t.Errorf("request path = %q", req.path)
	}
}

func TestCreateContactValidatesBeforeSending(t *testing.T) {
	long := strings.Repeat("x", maxContactFieldLen+1)
	cases := map[string]struct {
		in   ContactCreateInput
		want string
	}{
		"email":          {ContactCreateInput{Emails: []string{"nope"}}, "invalid contact email"},
		"business phone": {ContactCreateInput{BusinessPhone: "abc"}, "invalid business phone"},
		"home phone":     {ContactCreateInput{HomePhone: "abc"}, "invalid home phone"},
		"mobile phone":   {ContactCreateInput{MobilePhone: "abc"}, "invalid mobile phone"},
		"birthday":       {ContactCreateInput{Birthday: "15/05/1990"}, "invalid birthday"},
		"first name":     {ContactCreateInput{FirstName: long}, "first name too long"},
		"notes":          {ContactCreateInput{PersonalNotes: strings.Repeat("x", maxContactNotesLen+1)}, "personal notes too long"},
		"street":         {ContactCreateInput{Address: &Address{Street: long}}, "street too long"},
		"category":       {ContactCreateInput{Categories: []string{long}}, "category too long"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			client, seen := contactRecorder(t, http.StatusCreated, `{"id":"c1"}`)
			_, err := client.CreateContact(context.Background(), "", &tc.in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("CreateContact error = %v, want %q", err, tc.want)
			}
			if len(*seen) != 0 {
				t.Errorf("Graph requests = %d, want 0", len(*seen))
			}
		})
	}
}

func TestUpdateContactSendsOnlyChangedFields(t *testing.T) {
	s := func(v string) *string { return &v }
	sl := func(v ...string) *[]string { x := append([]string{}, v...); return &x }
	cases := []struct {
		name string
		in   ContactUpdateInput
		want string
	}{
		{
			name: "every field",
			in: ContactUpdateInput{
				FirstName: s("A"), LastName: s("B"), Emails: sl("a@x.com"),
				BusinessPhone: s("1"), HomePhone: s("2"), MobilePhone: s("3"),
				Company: s("C"), JobTitle: s("J"), Department: s("D"), Birthday: s("1990-05-15"),
				PersonalNotes: s("N"), Manager: s("M"), MiddleName: s("Mi"), NickName: s("Ni"),
				Categories: sl("Red"), Address: &Address{Street: "S"}, AddressType: "other",
			},
			want: `{"@odata.type":"#microsoft.graph.contact","categories":["Red"],"birthday":"1990-05-15T00:00:00Z",
				"businessPhones":["1"],"companyName":"C","department":"D","emailAddresses":[{"address":"a@x.com"}],
				"givenName":"A","homePhones":["2"],"jobTitle":"J","manager":"M","middleName":"Mi","mobilePhone":"3",
				"nickName":"Ni","otherAddress":{"city":"","countryOrRegion":"","postalCode":"","state":"","street":"S"},
				"personalNotes":"N","surname":"B"}`,
		},
		{
			name: "every field cleared",
			in: ContactUpdateInput{
				FirstName: s(""), LastName: s(""), Emails: sl(), BusinessPhone: s(""), HomePhone: s(""), MobilePhone: s(""),
				Company: s(""), JobTitle: s(""), Department: s(""), Birthday: s(""), PersonalNotes: s(""), Manager: s(""),
				MiddleName: s(""), NickName: s(""), Categories: sl(), Address: &Address{},
			},
			want: `{"birthday":null,"@odata.type":"#microsoft.graph.contact","categories":[],
				"businessAddress":{"city":"","countryOrRegion":"","postalCode":"","state":"","street":""},
				"businessPhones":[],"companyName":"","department":"","emailAddresses":[],"givenName":"","homePhones":[],
				"jobTitle":"","manager":"","middleName":"","mobilePhone":"","nickName":"","personalNotes":"","surname":""}`,
		},
		{
			name: "blank emails skipped",
			in:   ContactUpdateInput{Emails: sl("", "z@x.com")},
			want: `{"@odata.type":"#microsoft.graph.contact","emailAddresses":[{"address":"z@x.com"}]}`,
		},
		{
			name: "home address",
			in:   ContactUpdateInput{Address: &Address{City: "Oslo"}, AddressType: "home"},
			want: `{"@odata.type":"#microsoft.graph.contact",
				"homeAddress":{"city":"Oslo","countryOrRegion":"","postalCode":"","state":"","street":""}}`,
		},
		{
			name: "nothing",
			in:   ContactUpdateInput{},
			want: `{"@odata.type":"#microsoft.graph.contact"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, seen := contactRecorder(t, http.StatusOK, contactFullJSON)
			contact, err := client.UpdateContact(context.Background(), "", "c1", &tc.in)
			if err != nil {
				t.Fatalf("UpdateContact: %v", err)
			}
			req := contactOneRequest(t, *seen)
			if req.method != http.MethodPatch || req.path != "/v1.0/me/contacts/c1" {
				t.Errorf("request = %s %s, want PATCH /v1.0/me/contacts/c1", req.method, req.path)
			}
			if got := req.header.Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q", got)
			}
			contactAssertBody(t, req.body, tc.want)
			if !reflect.DeepEqual(*contact, contactFullWant) {
				t.Errorf("contact = %#v", *contact)
			}
		})
	}
}

func TestUpdateContactValidatesBeforeSending(t *testing.T) {
	s := func(v string) *string { return &v }
	cases := map[string]struct {
		id   string
		in   ContactUpdateInput
		want string
	}{
		"contact ID":   {"bad id", ContactUpdateInput{}, "contact ID contains invalid characters"},
		"email":        {"c1", ContactUpdateInput{Emails: &[]string{"nope"}}, "invalid contact email"},
		"mobile phone": {"c1", ContactUpdateInput{MobilePhone: s("abc")}, "invalid mobile phone"},
		"birthday":     {"c1", ContactUpdateInput{Birthday: s("1890-01-01")}, "invalid birthday"},
		"company":      {"c1", ContactUpdateInput{Company: s(strings.Repeat("x", maxContactFieldLen+1))}, "company too long"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			client, seen := contactRecorder(t, http.StatusOK, `{"id":"c1"}`)
			_, err := client.UpdateContact(context.Background(), "", tc.id, &tc.in)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("UpdateContact error = %v, want %q", err, tc.want)
			}
			if len(*seen) != 0 {
				t.Errorf("Graph requests = %d, want 0", len(*seen))
			}
		})
	}
}

func TestUpdateContactInAnotherMailboxExplainsRefusal(t *testing.T) {
	client := testGraphClient(t, func(req *http.Request) *http.Response {
		if req.URL.Path != "/v1.0/users/team@example.com/contacts/c1" {
			t.Errorf("request path = %q", req.URL.Path)
		}
		return replyDraftErrorResponse(req, http.StatusForbidden, "ErrorAccessDenied", "Access is denied.")
	})
	_, err := client.UpdateContact(context.Background(), "team@example.com", "c1", &ContactUpdateInput{})
	if err == nil {
		t.Fatal("UpdateContact: want an error")
	}
	for _, want := range []string{"updating contact in team@example.com", "Contacts.ReadWrite.Shared"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

func TestDeleteContactAddressesTheRequestedMailbox(t *testing.T) {
	for _, tc := range []struct{ target, wantPath string }{
		{"", "/v1.0/me/contacts/c1"},
		{"team@example.com", "/v1.0/users/team@example.com/contacts/c1"},
	} {
		t.Run("target="+tc.target, func(t *testing.T) {
			client, seen := contactRecorder(t, http.StatusNoContent, "")
			if err := client.DeleteContact(context.Background(), tc.target, "c1"); err != nil {
				t.Fatalf("DeleteContact: %v", err)
			}
			req := contactOneRequest(t, *seen)
			if req.method != http.MethodDelete || req.path != tc.wantPath || len(req.body) != 0 {
				t.Errorf("request = %s %q body %q, want DELETE %q", req.method, req.path, req.body, tc.wantPath)
			}
		})
	}
}

func TestContactWritesRefusedWithoutWriteAccess(t *testing.T) {
	client, seen := contactRecorder(t, http.StatusOK, `{"id":"c1"}`)
	client.noWrite = true
	ctx := context.Background()
	for name, call := range map[string]func() error{
		"create": func() error { _, err := client.CreateContact(ctx, "", &ContactCreateInput{FirstName: "A"}); return err },
		"update": func() error { _, err := client.UpdateContact(ctx, "", "c1", &ContactUpdateInput{}); return err },
		"delete": func() error { return client.DeleteContact(ctx, "", "c1") },
	} {
		if err := call(); !errors.Is(err, ErrNoWrite) {
			t.Errorf("%s error = %v, want ErrNoWrite", name, err)
		}
	}
	if len(*seen) != 0 {
		t.Errorf("Graph requests = %d, want 0", len(*seen))
	}
}
