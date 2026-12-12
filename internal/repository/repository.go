package repository

import (
	"context"

	"eventkit/internal/domain"
)

type MaterialRepository interface {
	ListMaterials(context.Context) ([]domain.Material, error)
	CreateMaterial(context.Context, domain.Material) (domain.Material, error)
	DeleteMaterial(context.Context, string) error
}

type TagRepository interface {
	ListTags(context.Context) ([]domain.Tag, error)
	CreateTag(context.Context, string) (domain.Tag, error)
	DeleteTag(context.Context, string) error
}

type EventRepository interface {
	ListEvents(context.Context) ([]domain.Event, error)
	CreateEvent(context.Context, domain.Event) (domain.Event, error)
	DeleteEvent(context.Context, string) error
}

type PackingRepository interface {
	ListAvailability(context.Context, string) ([]domain.Material, error)
	ListPackingLines(context.Context, string) ([]domain.PackingLine, error)
	AddPackingLine(context.Context, string, string, int) (domain.PackingLine, error)
	RemovePackingLine(context.Context, string, string) error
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

type Store interface {
	MaterialRepository
	TagRepository
	EventRepository
	PackingRepository
	DocumentRepository
	DashboardRepository
}
