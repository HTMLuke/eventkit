package domain

import (
	"errors"
	"time"
)

var (
	ErrNotFound                    = errors.New("record not found")
	ErrConflict                    = errors.New("requested quantity exceeds availability")
	ErrInvalidInput                = errors.New("invalid input")
	ErrAlreadyExists               = errors.New("record already exists")
	ErrInUse                       = errors.New("record is in use")
	ErrLastAdmin                   = errors.New("cannot demote the last administrator")
	ErrUnauthorized                = errors.New("invalid credentials")
	ErrInvalidTOTP                 = errors.New("invalid or expired authenticator code")
	ErrInvalidPasskey              = errors.New("invalid or expired passkey challenge")
	ErrInvalidCurrentPassword      = errors.New("current password is incorrect")
	ErrMFAFactorRequired           = errors.New("at least one second factor must remain enabled")
	ErrMFAReauthenticationRequired = errors.New("verify your second factor again before viewing or changing security settings")
)

const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

const MFAReauthenticationWindow = 5 * time.Minute

type Material struct {
	ID             string    `json:"id"`
	SKU            string    `json:"sku"`
	Name           string    `json:"name"`
	Category       string    `json:"category"`
	TagID          string    `json:"tag_id,omitempty"`
	Tag            string    `json:"tag"`
	TotalQuantity  int       `json:"total_quantity"`
	AvailableNow   int       `json:"available_now"`
	DailyRateCents int64     `json:"daily_rate_cents"`
	WeightGrams    int       `json:"weight_grams"`
	HasPicture     bool      `json:"has_picture"`
	Cases          []Case    `json:"cases,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type EventScheduleDay struct {
	Date      string `json:"date"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
}

type Event struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	CustomerID   string             `json:"customer_id,omitempty"`
	CustomerName string             `json:"customer_name"`
	Location     string             `json:"location"`
	StartsOn     string             `json:"starts_on"`
	EndsOn       string             `json:"ends_on"`
	Status       string             `json:"status"`
	Schedule     []EventScheduleDay `json:"schedule,omitempty"`
	CreatedAt    string             `json:"created_at"`
}

type PackingLine struct {
	ID             string `json:"id"`
	MaterialID     string `json:"material_id"`
	MaterialName   string `json:"material_name"`
	SKU            string `json:"sku"`
	Tag            string `json:"tag"`
	Quantity       int    `json:"quantity"`
	DirectQuantity int    `json:"direct_quantity"`
	Available      int    `json:"available"`
}

type EventSetAssignment struct {
	ID       string `json:"id"`
	EventID  string `json:"event_id"`
	SetID    string `json:"set_id"`
	SetName  string `json:"set_name"`
	Quantity int    `json:"quantity"`
}

type EventCaseAssignment struct {
	ID       string `json:"id"`
	EventID  string `json:"event_id"`
	CaseID   string `json:"case_id"`
	Number   string `json:"number"`
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
}

type StockConflict struct {
	EventID                 string          `json:"event_id"`
	EventName               string          `json:"event_name"`
	MaterialID              string          `json:"material_id"`
	MaterialName            string          `json:"material_name"`
	Needed                  int             `json:"needed"`
	Available               int             `json:"available"`
	Missing                 int             `json:"missing"`
	DirectIndividualBooking bool            `json:"direct_individual_booking"`
	DirectBookings          []DirectBooking `json:"direct_bookings"`
}

type DirectBooking struct {
	PackingLineID string `json:"packing_line_id"`
	EventID       string `json:"event_id"`
	EventName     string `json:"event_name"`
	Quantity      int    `json:"quantity"`
}

type ConflictResolution struct {
	Resolve        string   `json:"resolve"`
	PackingLineIDs []string `json:"packing_line_ids"`
}

type StockConflictError struct {
	Conflicts []StockConflict
}

func (e *StockConflictError) Error() string {
	return "requested change would overbook material"
}

type Tag struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type Case struct {
	ID        string    `json:"id"`
	Number    string    `json:"number"`
	Name      string    `json:"name"`
	TagID     string    `json:"tag_id,omitempty"`
	Tag       string    `json:"tag"`
	Quantity  int       `json:"quantity,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type CaseTransferSource struct {
	CaseID   string `json:"case_id"`
	Quantity int    `json:"quantity"`
}

type CaseMaterial struct {
	ID           string `json:"id"`
	CaseID       string `json:"case_id"`
	MaterialID   string `json:"material_id"`
	MaterialName string `json:"material_name"`
	Quantity     int    `json:"quantity"`
}

type DocumentLineInput struct {
	Description string `json:"description"`
	Tag         string `json:"tag"`
	Quantity    int    `json:"quantity"`
	UnitCents   int64  `json:"unit_cents"`
	TaxRateBPS  int    `json:"tax_rate_bps"`
}

type DocumentInput struct {
	Kind          string              `json:"kind"`
	EventID       string              `json:"event_id,omitempty"`
	CustomerName  string              `json:"customer_name"`
	CustomerEmail string              `json:"customer_email"`
	Street        string              `json:"street"`
	PostalCode    string              `json:"postal_code"`
	City          string              `json:"city"`
	CountryCode   string              `json:"country_code"`
	Currency      string              `json:"currency"`
	DueDate       string              `json:"due_date"`
	Lines         []DocumentLineInput `json:"lines"`
}

type DocumentLine struct {
	Description string `json:"description"`
	Tag         string `json:"tag"`
	Quantity    int    `json:"quantity"`
	UnitCents   int64  `json:"unit_cents"`
	TaxRateBPS  int    `json:"tax_rate_bps"`
	NetCents    int64  `json:"net_cents"`
	TaxCents    int64  `json:"tax_cents"`
}

type Document struct {
	ID            string         `json:"id"`
	EventID       string         `json:"event_id,omitempty"`
	Number        string         `json:"number"`
	Kind          string         `json:"kind"`
	Status        string         `json:"status"`
	CustomerName  string         `json:"customer_name"`
	CustomerEmail string         `json:"customer_email"`
	Street        string         `json:"street"`
	PostalCode    string         `json:"postal_code"`
	City          string         `json:"city"`
	CountryCode   string         `json:"country_code"`
	Currency      string         `json:"currency"`
	IssueDate     string         `json:"issue_date"`
	DueDate       string         `json:"due_date"`
	NetCents      int64          `json:"net_cents"`
	TaxCents      int64          `json:"tax_cents"`
	GrossCents    int64          `json:"gross_cents"`
	Lines         []DocumentLine `json:"lines,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
}

type Dashboard struct {
	MaterialCount  int     `json:"material_count"`
	AvailableUnits int     `json:"available_units"`
	UpcomingEvents int     `json:"upcoming_events"`
	OpenQuotes     int     `json:"open_quotes"`
	RecentEvents   []Event `json:"recent_events"`
}
type Set struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	ItemCount int       `json:"item_count"`
	CreatedAt time.Time `json:"created_at"`
}

type SetItem struct {
	ID           string `json:"id"`
	SetID        string `json:"set_id"`
	Type         string `json:"type"`
	CaseID       string `json:"case_id,omitempty"`
	CaseNumber   string `json:"case_number,omitempty"`
	CaseName     string `json:"case_name,omitempty"`
	MaterialID   string `json:"material_id,omitempty"`
	MaterialName string `json:"material_name,omitempty"`
	Quantity     int    `json:"quantity"`
}

type Customer struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContactName string `json:"contact_name,omitempty"`
	Email       string `json:"email,omitempty"`
	Phone       string `json:"phone,omitempty"`
	Street      string `json:"street,omitempty"`
	PostalCode  string `json:"postal_code,omitempty"`
	City        string `json:"city,omitempty"`
	Country     string `json:"country,omitempty"`
	VatID       string `json:"vat_id,omitempty"`
	Notes       string `json:"notes,omitempty"`
	EventCount  int    `json:"event_count"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type CustomerInput struct {
	Name        string `json:"name"`
	ContactName string `json:"contact_name"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Street      string `json:"street"`
	PostalCode  string `json:"postal_code"`
	City        string `json:"city"`
	Country     string `json:"country"`
	VatID       string `json:"vat_id"`
	Notes       string `json:"notes"`
}

type OrganizationSettings struct {
	Name        string `json:"name"`
	Street      string `json:"street"`
	PostalCode  string `json:"postal_code"`
	City        string `json:"city"`
	CountryCode string `json:"country_code"`
	VATID       string `json:"vat_id"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
}

type BillingSettings struct {
	Profile            string `json:"profile"`
	DefaultCurrency    string `json:"default_currency"`
	Language                   string `json:"language"`
	DateFormat                 string `json:"date_format"`
	DefaultStaffHourlyRateCents int64  `json:"default_staff_hourly_rate_cents"`
	IBAN                       string `json:"iban"`
	BIC                string `json:"bic"`
	EndpointID         string `json:"endpoint_id"`
	EndpointScheme     string `json:"endpoint_scheme"`
	ZeroTaxCategory    string `json:"zero_tax_category"`
	TaxExemptionReason string `json:"tax_exemption_reason"`
	QuoteIntroDE       string `json:"quote_intro_de"`
	QuoteOutroDE       string `json:"quote_outro_de"`
	QuoteIntroEN       string `json:"quote_intro_en"`
	QuoteOutroEN       string `json:"quote_outro_en"`
	InvoiceIntroDE     string `json:"invoice_intro_de"`
	InvoiceOutroDE     string `json:"invoice_outro_de"`
	InvoiceIntroEN     string `json:"invoice_intro_en"`
	InvoiceOutroEN     string `json:"invoice_outro_en"`
}

type WorkspaceSettings struct {
	Organization OrganizationSettings `json:"organization"`
	Billing      BillingSettings      `json:"billing"`
}

type StaffMember struct {
	ID              string    `json:"id"`
	UserID          string    `json:"user_id,omitempty"`
	Username        string    `json:"username,omitempty"`
	FirstName       string    `json:"first_name"`
	LastName        string    `json:"last_name"`
	Role            string    `json:"role"`
	Email           string    `json:"email"`
	Phone           string    `json:"phone"`
	Notes           string    `json:"notes"`
	HourlyRateCents int64     `json:"hourly_rate_cents"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type EventStaffAssignment struct {
	ID              string `json:"id"`
	EventID         string `json:"event_id"`
	StaffID         string `json:"staff_id"`
	FirstName       string `json:"first_name"`
	LastName        string `json:"last_name"`
	Username        string `json:"username,omitempty"`
	Role            string `json:"role"`
	HourlyRateCents int64  `json:"hourly_rate_cents"`
}

type StaffAvailability struct {
	ID                string `json:"id"`
	FirstName         string `json:"first_name"`
	LastName          string `json:"last_name"`
	Username          string `json:"username,omitempty"`
	Role              string `json:"role"`
	HourlyRateCents   int64  `json:"hourly_rate_cents"`
	Available         bool   `json:"available"`
	ConflictEventName string `json:"conflict_event_name,omitempty"`
}

func CalculateTaxCents(netCents int64, rateBPS int) int64 {
	return (netCents/10000)*int64(rateBPS) + ((netCents%10000)*int64(rateBPS)+5000)/10000
}
