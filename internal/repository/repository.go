package repository

import (
	"context"
	"time"

	"eventkit/internal/domain"
)

type MaterialRepository interface {
	ListMaterials(context.Context) ([]domain.Material, error)
	CreateMaterial(context.Context, domain.Material) (domain.Material, error)
	CreateMaterialsBulk(context.Context, []domain.Material) ([]domain.Material, error)
	UpdateMaterial(context.Context, string, domain.Material) (domain.Material, error)
	DeleteMaterial(context.Context, string) error
	GetMaterialPicture(context.Context, string) ([]byte, string, error)
	SetMaterialPicture(context.Context, string, []byte, string) error
	DeleteMaterialPicture(context.Context, string) error
}

type TagRepository interface {
	ListTags(context.Context) ([]domain.Tag, error)
	CreateTag(context.Context, string) (domain.Tag, error)
	CreateTagsBulk(context.Context, []string) ([]domain.Tag, error)
	DeleteTag(context.Context, string) error
}

type CaseRepository interface {
	ListCases(context.Context) ([]domain.Case, error)
	CreateCase(context.Context, string, string, string) (domain.Case, error)
	UpdateCase(context.Context, string, string, string) (domain.Case, error)
	DeleteCase(context.Context, string) error
	ListCaseMaterials(context.Context, string) ([]domain.CaseMaterial, error)
	AddCaseMaterial(context.Context, string, string, int, []domain.CaseTransferSource, domain.ConflictResolution) (domain.CaseMaterial, error)
	RemoveCaseMaterial(context.Context, string, string) error
}

type EventRepository interface {
	ListEvents(context.Context) ([]domain.Event, error)
	CreateEvent(context.Context, domain.Event) (domain.Event, error)
	DeleteEvent(context.Context, string) error
}

type PackingRepository interface {
	ListAvailability(context.Context, string) ([]domain.Material, error)
	ListPackingLines(context.Context, string) ([]domain.PackingLine, error)
	AddPackingLine(context.Context, string, string, int, domain.ConflictResolution) (domain.PackingLine, error)
	RemovePackingLine(context.Context, string, string) error
	ListEventSets(context.Context, string) ([]domain.EventSetAssignment, error)
	AddEventSet(context.Context, string, string, int, domain.ConflictResolution) (domain.EventSetAssignment, error)
	RemoveEventSet(context.Context, string, string) error
	ListEventCases(context.Context, string) ([]domain.EventCaseAssignment, error)
	AddEventCase(context.Context, string, string, int, domain.ConflictResolution) (domain.EventCaseAssignment, error)
	RemoveEventCase(context.Context, string, string) error
}

type DocumentRepository interface {
	ListDocuments(context.Context) ([]domain.Document, error)
	GetDocument(context.Context, string) (domain.Document, error)
	CreateDocument(context.Context, domain.DocumentInput) (domain.Document, error)
	DeleteDocument(context.Context, string) error
}

type DashboardRepository interface {
	Dashboard(context.Context) (domain.Dashboard, error)
}

type CustomerRepository interface {
	ListCustomers(ctx context.Context, query string) ([]domain.Customer, error)
	GetCustomer(ctx context.Context, id string) (domain.Customer, error)
	CreateCustomer(ctx context.Context, input domain.CustomerInput) (domain.Customer, error)
	UpdateCustomer(ctx context.Context, id string, input domain.CustomerInput) (domain.Customer, error)
	DeleteCustomer(ctx context.Context, id string) error
}

type UserRepository interface {
	HasUsers(context.Context) (bool, error)
	CreateInitialAdmin(context.Context, string, string) error
	ResetInitialAdmin(context.Context, string, string) error
	GetAuthUserByUsername(context.Context, string) (domain.User, string, error)
	GetAuthUserByID(context.Context, string) (domain.User, string, error)
	ListUsers(context.Context) ([]domain.User, error)
	CreateUser(ctx context.Context, username, passwordHash, role, firstName, lastName string) (domain.User, error)
	UpdateUser(ctx context.Context, id, username, passwordHash, role, firstName, lastName string) (domain.User, error)
	ChangePassword(context.Context, string, string, string) error
	SetPendingTOTP(context.Context, string, []byte) error
	GetTOTPSecret(context.Context, string) ([]byte, error)
	TOTPAttemptAllowed(context.Context, string) (bool, error)
	RecordTOTPFailure(context.Context, string) error
	CompleteTOTPEnrollment(context.Context, string, string, int64) error
	VerifyTOTPSession(context.Context, string, string, int64) error
	ListWebAuthnCredentials(context.Context, string) ([][]byte, error)
	ListWebAuthnCredentialLabels(context.Context, string) (map[string]string, error)
	RenameWebAuthnCredential(context.Context, string, []byte, string) error
	SaveWebAuthnCeremony(context.Context, string, string, string, []byte, time.Time) error
	ConsumeWebAuthnCeremony(context.Context, string, string) (string, []byte, error)
	CompleteWebAuthnRegistration(context.Context, string, string, []byte, []byte) error
	CompleteWebAuthnLogin(context.Context, string, string, []byte, []byte) error
	DisableTOTP(context.Context, string, string) error
	DeleteWebAuthnCredential(context.Context, string, string, []byte) error
	CreateSession(context.Context, string, string, string, time.Time) error
	GetSession(context.Context, string) (domain.User, string, error)
	DeleteSession(context.Context, string) error
	DeleteSessionsForUser(context.Context, string) error
	DeleteExpiredSessions(context.Context) error
}

type SetRepository interface {
	ListSets(context.Context) ([]domain.Set, error)
	CreateSet(context.Context, string) (domain.Set, error)
	UpdateSet(context.Context, string, string) (domain.Set, error)
	DeleteSet(context.Context, string) error
	ListSetItems(context.Context, string) ([]domain.SetItem, error)
	AddSetItem(context.Context, string, string, string, int, domain.ConflictResolution) (domain.SetItem, error)
	RemoveSetItem(context.Context, string, string) error
}

type SettingsRepository interface {
	GetWorkspaceSettings(context.Context) (domain.WorkspaceSettings, error)
	SaveWorkspaceSettings(context.Context, domain.WorkspaceSettings) (domain.WorkspaceSettings, error)
}

type StaffRepository interface {
	ListStaff(context.Context) ([]domain.StaffMember, error)
	CreateStaff(context.Context, domain.StaffMember) (domain.StaffMember, error)
	UpdateStaff(context.Context, string, domain.StaffMember) (domain.StaffMember, error)
	DeleteStaff(context.Context, string) error
	ListEventStaff(context.Context, string) ([]domain.EventStaffAssignment, error)
	ListStaffAvailability(context.Context, string) ([]domain.StaffAvailability, error)
	AddEventStaff(context.Context, string, string) (domain.EventStaffAssignment, error)
	RemoveEventStaff(context.Context, string, string) error
}

type Store interface {
	MaterialRepository
	TagRepository
	CaseRepository
	SetRepository
	EventRepository
	PackingRepository
	DocumentRepository
	DashboardRepository
	UserRepository
	CustomerRepository
	SettingsRepository
	StaffRepository
}
