package graphapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/microsoftgraph/msgraph-sdk-go/models"
)

// safeSearchQuery matches only alphanumeric, spaces, @, dots, hyphens, underscores.
var safeSearchQuery = regexp.MustCompile(`^[a-zA-Z0-9 @._-]+$`)

// allowedContactOrderBy is the set of valid $orderby values for contacts.
var allowedContactOrderBy = map[string]bool{
	"displayName": true,
	"givenName":   true,
	"surname":     true,
}

// contactSelectFields is the list of fields to fetch from the Graph API for contacts.
var contactSelectFields = []string{
	"id", "displayName", "givenName", "surname", "middleName", "nickName",
	"emailAddresses", "businessPhones", "homePhones", "mobilePhone", "imAddresses",
	"companyName", "jobTitle", "department", "officeLocation", "profession", "manager", "assistantName",
	"birthday", "personalNotes", "spouseName", "children", "categories",
	"businessHomePage", "businessAddress", "homeAddress", "otherAddress", "createdDateTime", "lastModifiedDateTime", "changeKey",
}

// contactODataType is the "@odata.type" the Graph SDK sent with every contact
// it created or updated.
const contactODataType = "#microsoft.graph.contact"

// contactWire is a Graph contact as it arrives on the wire.
type contactWire struct {
	ID                   string              `json:"id"`
	CreatedDateTime      *contactTime        `json:"createdDateTime"`
	LastModifiedDateTime *contactTime        `json:"lastModifiedDateTime"`
	ChangeKey            string              `json:"changeKey"`
	DisplayName          string              `json:"displayName"`
	GivenName            string              `json:"givenName"`
	Surname              string              `json:"surname"`
	MiddleName           string              `json:"middleName"`
	NickName             string              `json:"nickName"`
	EmailAddresses       []wireEmailAddress  `json:"emailAddresses"`
	BusinessPhones       []string            `json:"businessPhones"`
	HomePhones           []string            `json:"homePhones"`
	MobilePhone          string              `json:"mobilePhone"`
	ImAddresses          []string            `json:"imAddresses"`
	CompanyName          string              `json:"companyName"`
	JobTitle             string              `json:"jobTitle"`
	Department           string              `json:"department"`
	OfficeLocation       string              `json:"officeLocation"`
	Profession           string              `json:"profession"`
	Manager              string              `json:"manager"`
	AssistantName        string              `json:"assistantName"`
	Birthday             *contactTime        `json:"birthday"`
	PersonalNotes        string              `json:"personalNotes"`
	SpouseName           string              `json:"spouseName"`
	Children             []string            `json:"children"`
	Categories           []string            `json:"categories"`
	BusinessHomePage     string              `json:"businessHomePage"`
	BusinessAddress      *contactWireAddress `json:"businessAddress"`
	HomeAddress          *contactWireAddress `json:"homeAddress"`
	OtherAddress         *contactWireAddress `json:"otherAddress"`
}

// contactWireAddress is a Graph physicalAddress. Empty parts are left out when
// it is sent, as the Graph SDK did when creating a contact.
type contactWireAddress struct {
	Street          string `json:"street,omitempty"`
	City            string `json:"city,omitempty"`
	State           string `json:"state,omitempty"`
	PostalCode      string `json:"postalCode,omitempty"`
	CountryOrRegion string `json:"countryOrRegion,omitempty"`
}

// contactTime is a Graph timestamp, parsed as the Graph SDK parsed it: RFC
// 3339, assuming the local zone when Graph sends none.
type contactTime time.Time

func (t *contactTime) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	if len(s) == 19 {
		s += time.Now().Format("-07:00")
	}
	parsed, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return err
	}
	*t = contactTime(parsed)
	return nil
}

// buildEmailAddresses validates and converts a slice of email strings to Graph email addresses.
func buildEmailAddresses(emails []string) ([]wireEmailAddress, error) {
	addrs := make([]wireEmailAddress, 0, len(emails))
	for _, e := range emails {
		if e == "" {
			continue
		}
		if err := ValidateEmail(e); err != nil {
			return nil, fmt.Errorf("invalid contact email: %w", err)
		}
		addrs = append(addrs, wireEmailAddress{Address: e})
	}
	return addrs, nil
}

// Address is a physical address.
type Address struct {
	Street          string `json:"street,omitempty" untrusted:"true"`
	City            string `json:"city,omitempty" untrusted:"true"`
	State           string `json:"state,omitempty" untrusted:"true"`
	PostalCode      string `json:"postalCode,omitempty" untrusted:"true"`
	CountryOrRegion string `json:"countryOrRegion,omitempty" untrusted:"true"`
}

// Contact is a simplified contact representation
type Contact struct {
	ID               string   `json:"id"`
	DisplayName      string   `json:"displayName" untrusted:"true"`
	FirstName        string   `json:"givenName" untrusted:"true"`
	LastName         string   `json:"surname" untrusted:"true"`
	MiddleName       string   `json:"middleName,omitempty" untrusted:"true"`
	NickName         string   `json:"nickName,omitempty" untrusted:"true"`
	Emails           []string `json:"emailAddresses"`
	BusinessPhones   []string `json:"businessPhones,omitempty"`
	HomePhones       []string `json:"homePhones,omitempty"`
	MobilePhone      string   `json:"mobilePhone,omitempty"`
	ImAddresses      []string `json:"imAddresses,omitempty"`
	Company          string   `json:"companyName" untrusted:"true"`
	JobTitle         string   `json:"jobTitle" untrusted:"true"`
	Department       string   `json:"department,omitempty" untrusted:"true"`
	OfficeLocation   string   `json:"officeLocation,omitempty" untrusted:"true"`
	Profession       string   `json:"profession,omitempty" untrusted:"true"`
	Manager          string   `json:"manager,omitempty" untrusted:"true"`
	AssistantName    string   `json:"assistantName,omitempty" untrusted:"true"`
	Birthday         string   `json:"birthday,omitempty"`
	PersonalNotes    string   `json:"personalNotes,omitempty" untrusted:"true" concise:"omit"`
	SpouseName       string   `json:"spouseName,omitempty" untrusted:"true"`
	Children         []string `json:"children,omitempty" untrusted:"true"`
	Categories       []string `json:"categories,omitempty"`
	BusinessHomePage string   `json:"businessHomePage,omitempty" untrusted:"true"`
	BusinessAddress  *Address `json:"businessAddress,omitempty" concise:"omit"`
	HomeAddress      *Address `json:"homeAddress,omitempty" concise:"omit"`
	OtherAddress     *Address `json:"otherAddress,omitempty" concise:"omit"`
	CreatedAt        string   `json:"createdDateTime,omitempty"`
	ModifiedAt       string   `json:"lastModifiedDateTime,omitempty"`
	ChangeKey        string   `json:"changeKey,omitempty"`
}

// ListContacts returns contacts from the target mailbox, or the signed-in
// user's mailbox when target is empty. Targeting another mailbox requires the
// calling token to carry Contacts.Read.Shared and the calling user to have
// Exchange Full Access delegation on the target.
func (c *Client) ListContacts(ctx context.Context, target string, top, skip int32, orderBy string) ([]Contact, error) {
	top = clampTop(top)

	query := url.Values{}
	query.Set("$top", strconv.Itoa(int(top)))
	query.Set("$select", strings.Join(contactSelectFields, ","))
	if skip > 0 {
		query.Set("$skip", strconv.Itoa(int(skip)))
	}
	if orderBy != "" {
		if !allowedContactOrderBy[orderBy] {
			return nil, fmt.Errorf("invalid orderBy value: %q", orderBy)
		}
		query.Set("$orderby", orderBy)
	}

	var resp *collectionPage[contactWire]
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: userPath(target, "contacts"), query: query}, &resp); err != nil {
		return nil, fmt.Errorf("listing contacts: %w", err)
	}
	if resp == nil {
		return nil, fmt.Errorf("listing contacts: %w", errNilResponse)
	}

	contacts := make([]Contact, 0, len(resp.Value))
	for _, ct := range resp.Value {
		contacts = append(contacts, contactFromWire(ct))
	}
	return contacts, nil
}

// GetContact returns a single contact from the target mailbox, or the signed-in
// user's mailbox when target is empty. See ListContacts for scope requirements.
func (c *Client) GetContact(ctx context.Context, target, contactID string) (*Contact, error) {
	if err := validateID(contactID, "contact ID"); err != nil {
		return nil, err
	}
	var ct *contactWire
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: userPath(target, "contacts", contactID)}, &ct); err != nil {
		return nil, fmt.Errorf("getting contact: %w", err)
	}
	if ct == nil {
		return nil, fmt.Errorf("getting contact: %w", errNilResponse)
	}
	contact := contactFromWire(*ct)
	return &contact, nil
}

// ContactCreateInput contains the fields for creating a contact.
type ContactCreateInput struct {
	FirstName     string
	LastName      string
	Emails        []string
	BusinessPhone string
	HomePhone     string
	MobilePhone   string
	Company       string
	JobTitle      string
	Department    string
	Birthday      string
	PersonalNotes string
	Manager       string
	MiddleName    string
	NickName      string
	Categories    []string
	Address       *Address
	AddressType   string // "business", "home", "other"
}

// ContactUpdateInput contains the fields for updating a contact. Nil pointers mean "don't change".
type ContactUpdateInput struct {
	FirstName     *string
	LastName      *string
	Emails        *[]string
	BusinessPhone *string
	HomePhone     *string
	MobilePhone   *string
	Company       *string
	JobTitle      *string
	Department    *string
	Birthday      *string
	PersonalNotes *string
	Manager       *string
	MiddleName    *string
	NickName      *string
	Categories    *[]string
	Address       *Address
	AddressType   string
}

// validateContactFieldLengths checks that string fields don't exceed safe limits.
func validateContactFieldLengths(fields map[string]string) error {
	for label, value := range fields {
		if value == "" {
			continue
		}
		if err := ValidateContactFieldLen(value, label, maxContactFieldLen); err != nil {
			return err
		}
	}
	return nil
}

// validateCategories checks that each category is within length limits.
func validateCategories(cats []string) error {
	for _, c := range cats {
		if err := ValidateContactFieldLen(c, "category", maxContactFieldLen); err != nil {
			return err
		}
	}
	return nil
}

// contactAddressProperty returns the Graph property an address of addressType
// is written to.
func contactAddressProperty(addressType string) string {
	switch addressType {
	case "home":
		return "homeAddress"
	case "other":
		return "otherAddress"
	default:
		return "businessAddress"
	}
}

// applyContactFields sets the Graph properties of a contact to create.
// Empty strings are skipped (not set). For updates, use applyContactUpdateFields.
func applyContactFields(ct map[string]any, in *ContactCreateInput) error {
	if err := validateContactFieldLengths(map[string]string{
		"first name":  in.FirstName,
		"last name":   in.LastName,
		"middle name": in.MiddleName,
		"nickname":    in.NickName,
		"company":     in.Company,
		"job title":   in.JobTitle,
		"department":  in.Department,
		"manager":     in.Manager,
	}); err != nil {
		return err
	}
	if in.PersonalNotes != "" {
		if err := ValidateContactFieldLen(in.PersonalNotes, "personal notes", maxContactNotesLen); err != nil {
			return err
		}
	}
	if in.Address != nil {
		if err := validateContactFieldLengths(map[string]string{
			"street":      in.Address.Street,
			"city":        in.Address.City,
			"state":       in.Address.State,
			"postal code": in.Address.PostalCode,
			"country":     in.Address.CountryOrRegion,
		}); err != nil {
			return err
		}
	}
	if in.FirstName != "" {
		ct["givenName"] = in.FirstName
	}
	if in.LastName != "" {
		ct["surname"] = in.LastName
	}
	if len(in.Emails) > 0 {
		addrs, err := buildEmailAddresses(in.Emails)
		if err != nil {
			return err
		}
		ct["emailAddresses"] = addrs
	}
	if in.BusinessPhone != "" {
		if err := ValidatePhone(in.BusinessPhone); err != nil {
			return fmt.Errorf("invalid business phone: %w", err)
		}
		ct["businessPhones"] = []string{in.BusinessPhone}
	}
	if in.HomePhone != "" {
		if err := ValidatePhone(in.HomePhone); err != nil {
			return fmt.Errorf("invalid home phone: %w", err)
		}
		ct["homePhones"] = []string{in.HomePhone}
	}
	if in.MobilePhone != "" {
		if err := ValidatePhone(in.MobilePhone); err != nil {
			return fmt.Errorf("invalid mobile phone: %w", err)
		}
		ct["mobilePhone"] = in.MobilePhone
	}
	if in.Company != "" {
		ct["companyName"] = in.Company
	}
	if in.JobTitle != "" {
		ct["jobTitle"] = in.JobTitle
	}
	if in.Department != "" {
		ct["department"] = in.Department
	}
	if in.Birthday != "" {
		t, err := ValidateBirthday(in.Birthday)
		if err != nil {
			return err
		}
		ct["birthday"] = t.Format(time.RFC3339)
	}
	if in.PersonalNotes != "" {
		ct["personalNotes"] = in.PersonalNotes
	}
	if in.Manager != "" {
		ct["manager"] = in.Manager
	}
	if in.MiddleName != "" {
		ct["middleName"] = in.MiddleName
	}
	if in.NickName != "" {
		ct["nickName"] = in.NickName
	}
	if len(in.Categories) > 0 {
		if err := validateCategories(in.Categories); err != nil {
			return err
		}
		ct["categories"] = in.Categories
	}
	if in.Address != nil {
		ct[contactAddressProperty(in.AddressType)] = buildPhysicalAddress(in.Address)
	}
	return nil
}

// buildPhysicalAddress creates a Graph address, skipping empty fields (for create).
func buildPhysicalAddress(a *Address) contactWireAddress {
	return contactWireAddress(*a)
}

// buildPhysicalAddressComplete creates a Graph address setting all fields
// including empty strings (for update, so cleared fields are sent to Graph).
func buildPhysicalAddressComplete(a *Address) map[string]string {
	return map[string]string{
		"street":          a.Street,
		"city":            a.City,
		"state":           a.State,
		"postalCode":      a.PostalCode,
		"countryOrRegion": a.CountryOrRegion,
	}
}

func (c *Client) CreateContact(ctx context.Context, target string, in *ContactCreateInput) (*Contact, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	ct := map[string]any{"@odata.type": contactODataType}
	if err := applyContactFields(ct, in); err != nil {
		return nil, err
	}

	var created *contactWire
	if err := c.rest.do(ctx, apiRequest{method: http.MethodPost, path: userPath(target, "contacts"), body: ct}, &created); err != nil {
		return nil, mailboxError("creating contact", target, contactsGrantHint, err)
	}
	if created == nil {
		return nil, fmt.Errorf("creating contact: %w", errNilResponse)
	}
	contact := contactFromWire(*created)
	return &contact, nil
}

// applyContactUpdateFields sets the Graph properties of a contact update.
// Unlike applyContactFields, this checks pointer presence (non-nil) rather than
// value emptiness, so that empty values can clear fields.
func applyContactUpdateFields(ct map[string]any, in *ContactUpdateInput) error {
	// Validate lengths for non-nil, non-empty fields.
	lenChecks := map[string]string{}
	for label, ptr := range map[string]*string{
		"first name":  in.FirstName,
		"last name":   in.LastName,
		"middle name": in.MiddleName,
		"nickname":    in.NickName,
		"company":     in.Company,
		"job title":   in.JobTitle,
		"department":  in.Department,
		"manager":     in.Manager,
	} {
		if ptr != nil {
			lenChecks[label] = *ptr
		}
	}
	if err := validateContactFieldLengths(lenChecks); err != nil {
		return err
	}
	if in.PersonalNotes != nil && *in.PersonalNotes != "" {
		if err := ValidateContactFieldLen(*in.PersonalNotes, "personal notes", maxContactNotesLen); err != nil {
			return err
		}
	}
	if in.Address != nil {
		if err := validateContactFieldLengths(map[string]string{
			"street":      in.Address.Street,
			"city":        in.Address.City,
			"state":       in.Address.State,
			"postal code": in.Address.PostalCode,
			"country":     in.Address.CountryOrRegion,
		}); err != nil {
			return err
		}
	}
	if in.FirstName != nil {
		ct["givenName"] = *in.FirstName
	}
	if in.LastName != nil {
		ct["surname"] = *in.LastName
	}
	if in.Emails != nil {
		if len(*in.Emails) == 0 {
			ct["emailAddresses"] = []wireEmailAddress{}
		} else {
			addrs, err := buildEmailAddresses(*in.Emails)
			if err != nil {
				return err
			}
			ct["emailAddresses"] = addrs
		}
	}
	if in.BusinessPhone != nil {
		if *in.BusinessPhone != "" {
			if err := ValidatePhone(*in.BusinessPhone); err != nil {
				return fmt.Errorf("invalid business phone: %w", err)
			}
			ct["businessPhones"] = []string{*in.BusinessPhone}
		} else {
			ct["businessPhones"] = []string{}
		}
	}
	if in.HomePhone != nil {
		if *in.HomePhone != "" {
			if err := ValidatePhone(*in.HomePhone); err != nil {
				return fmt.Errorf("invalid home phone: %w", err)
			}
			ct["homePhones"] = []string{*in.HomePhone}
		} else {
			ct["homePhones"] = []string{}
		}
	}
	if in.MobilePhone != nil {
		if *in.MobilePhone != "" {
			if err := ValidatePhone(*in.MobilePhone); err != nil {
				return fmt.Errorf("invalid mobile phone: %w", err)
			}
		}
		ct["mobilePhone"] = *in.MobilePhone
	}
	if in.Company != nil {
		ct["companyName"] = *in.Company
	}
	if in.JobTitle != nil {
		ct["jobTitle"] = *in.JobTitle
	}
	if in.Department != nil {
		ct["department"] = *in.Department
	}
	if in.Birthday != nil {
		if *in.Birthday != "" {
			t, err := ValidateBirthday(*in.Birthday)
			if err != nil {
				return err
			}
			ct["birthday"] = t.Format(time.RFC3339)
		} else {
			ct["birthday"] = nil
		}
	}
	if in.PersonalNotes != nil {
		ct["personalNotes"] = *in.PersonalNotes
	}
	if in.Manager != nil {
		ct["manager"] = *in.Manager
	}
	if in.MiddleName != nil {
		ct["middleName"] = *in.MiddleName
	}
	if in.NickName != nil {
		ct["nickName"] = *in.NickName
	}
	if in.Categories != nil {
		if len(*in.Categories) > 0 {
			if err := validateCategories(*in.Categories); err != nil {
				return err
			}
		}
		ct["categories"] = *in.Categories
	}
	if in.Address != nil {
		ct[contactAddressProperty(in.AddressType)] = buildPhysicalAddressComplete(in.Address)
	}
	return nil
}

func (c *Client) UpdateContact(ctx context.Context, target, contactID string, in *ContactUpdateInput) (*Contact, error) {
	if err := c.ensureWritable(); err != nil {
		return nil, err
	}
	if err := validateID(contactID, "contact ID"); err != nil {
		return nil, err
	}

	ct := map[string]any{"@odata.type": contactODataType}
	if err := applyContactUpdateFields(ct, in); err != nil {
		return nil, err
	}

	var updated *contactWire
	if err := c.rest.do(ctx, apiRequest{method: http.MethodPatch, path: userPath(target, "contacts", contactID), body: ct}, &updated); err != nil {
		return nil, mailboxError("updating contact", target, contactsGrantHint, err)
	}
	if updated == nil {
		return nil, fmt.Errorf("updating contact: %w", errNilResponse)
	}
	contact := contactFromWire(*updated)
	return &contact, nil
}

func (c *Client) DeleteContact(ctx context.Context, target, contactID string) error {
	if err := c.ensureWritable(); err != nil {
		return err
	}
	if err := validateID(contactID, "contact ID"); err != nil {
		return err
	}
	err := c.rest.do(ctx, apiRequest{method: http.MethodDelete, path: userPath(target, "contacts", contactID)}, nil)
	if err != nil {
		return mailboxError("deleting contact", target, contactsGrantHint, err)
	}
	return nil
}

// SearchContacts runs a prefix search against contacts in the target mailbox,
// or the signed-in user's mailbox when target is empty. See ListContacts for
// scope requirements.
func (c *Client) SearchContacts(ctx context.Context, target, query string, top int32) ([]Contact, error) {
	top = clampTop(top)
	// Strict allowlist: only safe characters permitted in search queries
	if !safeSearchQuery.MatchString(query) {
		return nil, fmt.Errorf("search query contains invalid characters: only letters, numbers, spaces, @, dots, hyphens, and underscores are allowed")
	}
	// Defense-in-depth: escape single quotes even though regex blocks them
	escaped := strings.ReplaceAll(query, "'", "''")
	filter := fmt.Sprintf("startswith(displayName,'%s') or startswith(givenName,'%s') or startswith(surname,'%s')", escaped, escaped, escaped)

	params := url.Values{}
	params.Set("$top", strconv.Itoa(int(top)))
	params.Set("$filter", filter)
	params.Set("$select", strings.Join(contactSelectFields, ","))

	var resp *collectionPage[contactWire]
	if err := c.rest.do(ctx, apiRequest{method: http.MethodGet, path: userPath(target, "contacts"), query: params}, &resp); err != nil {
		return nil, fmt.Errorf("searching contacts: %w", err)
	}
	if resp == nil {
		return nil, fmt.Errorf("searching contacts: %w", errNilResponse)
	}

	contacts := make([]Contact, 0, len(resp.Value))
	for _, ct := range resp.Value {
		contacts = append(contacts, contactFromWire(ct))
	}
	return contacts, nil
}

// contactAddressFromWire returns nil for a missing address or one with every
// part empty.
func contactAddressFromWire(addr *contactWireAddress) *Address {
	if addr == nil || *addr == (contactWireAddress{}) {
		return nil
	}
	a := Address(*addr)
	return &a
}

func contactFromWire(ct contactWire) Contact {
	contact := Contact{
		ID:               ct.ID,
		ChangeKey:        ct.ChangeKey,
		DisplayName:      ct.DisplayName,
		FirstName:        ct.GivenName,
		LastName:         ct.Surname,
		MiddleName:       ct.MiddleName,
		NickName:         ct.NickName,
		BusinessPhones:   ct.BusinessPhones,
		HomePhones:       ct.HomePhones,
		MobilePhone:      ct.MobilePhone,
		ImAddresses:      ct.ImAddresses,
		Company:          ct.CompanyName,
		JobTitle:         ct.JobTitle,
		Department:       ct.Department,
		OfficeLocation:   ct.OfficeLocation,
		Profession:       ct.Profession,
		Manager:          ct.Manager,
		AssistantName:    ct.AssistantName,
		PersonalNotes:    ct.PersonalNotes,
		SpouseName:       ct.SpouseName,
		Children:         ct.Children,
		Categories:       ct.Categories,
		BusinessHomePage: ct.BusinessHomePage,
		BusinessAddress:  contactAddressFromWire(ct.BusinessAddress),
		HomeAddress:      contactAddressFromWire(ct.HomeAddress),
		OtherAddress:     contactAddressFromWire(ct.OtherAddress),
	}
	if ct.CreatedDateTime != nil {
		contact.CreatedAt = time.Time(*ct.CreatedDateTime).Format(time.RFC3339)
	}
	if ct.LastModifiedDateTime != nil {
		contact.ModifiedAt = time.Time(*ct.LastModifiedDateTime).Format(time.RFC3339)
	}
	for _, e := range ct.EmailAddresses {
		if e.Address != "" {
			contact.Emails = append(contact.Emails, e.Address)
		}
	}
	if ct.Birthday != nil {
		contact.Birthday = time.Time(*ct.Birthday).Format("2006-01-02")
	}
	return contact
}

// convertAddress and convertContact map the Graph SDK's models for delta.go,
// which still uses the SDK.
func convertAddress(addr models.PhysicalAddressable) *Address {
	if addr == nil {
		return nil
	}
	a := Address{}
	if addr.GetStreet() != nil {
		a.Street = *addr.GetStreet()
	}
	if addr.GetCity() != nil {
		a.City = *addr.GetCity()
	}
	if addr.GetState() != nil {
		a.State = *addr.GetState()
	}
	if addr.GetPostalCode() != nil {
		a.PostalCode = *addr.GetPostalCode()
	}
	if addr.GetCountryOrRegion() != nil {
		a.CountryOrRegion = *addr.GetCountryOrRegion()
	}
	if a == (Address{}) {
		return nil
	}
	return &a
}

func convertContact(ct models.Contactable) Contact {
	contact := Contact{}
	if ct.GetId() != nil {
		contact.ID = *ct.GetId()
	}
	if ct.GetCreatedDateTime() != nil {
		contact.CreatedAt = ct.GetCreatedDateTime().Format(time.RFC3339)
	}
	if ct.GetLastModifiedDateTime() != nil {
		contact.ModifiedAt = ct.GetLastModifiedDateTime().Format(time.RFC3339)
	}
	if ct.GetChangeKey() != nil {
		contact.ChangeKey = *ct.GetChangeKey()
	}
	if ct.GetDisplayName() != nil {
		contact.DisplayName = *ct.GetDisplayName()
	}
	if ct.GetGivenName() != nil {
		contact.FirstName = *ct.GetGivenName()
	}
	if ct.GetSurname() != nil {
		contact.LastName = *ct.GetSurname()
	}
	if ct.GetMiddleName() != nil {
		contact.MiddleName = *ct.GetMiddleName()
	}
	if ct.GetNickName() != nil {
		contact.NickName = *ct.GetNickName()
	}
	for _, e := range ct.GetEmailAddresses() {
		if e.GetAddress() != nil {
			contact.Emails = append(contact.Emails, *e.GetAddress())
		}
	}
	contact.BusinessPhones = ct.GetBusinessPhones()
	contact.HomePhones = ct.GetHomePhones()
	if ct.GetMobilePhone() != nil {
		contact.MobilePhone = *ct.GetMobilePhone()
	}
	contact.ImAddresses = ct.GetImAddresses()
	if ct.GetCompanyName() != nil {
		contact.Company = *ct.GetCompanyName()
	}
	if ct.GetJobTitle() != nil {
		contact.JobTitle = *ct.GetJobTitle()
	}
	if ct.GetDepartment() != nil {
		contact.Department = *ct.GetDepartment()
	}
	if ct.GetOfficeLocation() != nil {
		contact.OfficeLocation = *ct.GetOfficeLocation()
	}
	if ct.GetProfession() != nil {
		contact.Profession = *ct.GetProfession()
	}
	if ct.GetManager() != nil {
		contact.Manager = *ct.GetManager()
	}
	if ct.GetAssistantName() != nil {
		contact.AssistantName = *ct.GetAssistantName()
	}
	if ct.GetBirthday() != nil {
		contact.Birthday = ct.GetBirthday().Format("2006-01-02")
	}
	if ct.GetPersonalNotes() != nil {
		contact.PersonalNotes = *ct.GetPersonalNotes()
	}
	if ct.GetSpouseName() != nil {
		contact.SpouseName = *ct.GetSpouseName()
	}
	contact.Children = ct.GetChildren()
	contact.Categories = ct.GetCategories()
	if ct.GetBusinessHomePage() != nil {
		contact.BusinessHomePage = *ct.GetBusinessHomePage()
	}
	contact.BusinessAddress = convertAddress(ct.GetBusinessAddress())
	contact.HomeAddress = convertAddress(ct.GetHomeAddress())
	contact.OtherAddress = convertAddress(ct.GetOtherAddress())
	return contact
}
