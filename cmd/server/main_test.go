package main

import (
	"net/url"
	"testing"
)

func TestConfiguredDatabaseURLUsesPostgresPasswordForLocalContainer(t *testing.T) {
	got, err := configuredDatabaseURL("", "local@password")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	password, ok := parsed.User.Password()
	if !ok || password != "local@password" {
		t.Fatalf("database URL password = %q, want configured password", password)
	}
	if parsed.Host != "localhost:5432" || parsed.Path != "/eventkit" {
		t.Fatalf("database URL address/path = %s%s", parsed.Host, parsed.Path)
	}
}

func TestConfiguredDatabaseURLPreservesExplicitURL(t *testing.T) {
	const explicitURL = "postgres://other:secret@db.example:5432/eventkit?sslmode=require"
	got, err := configuredDatabaseURL(explicitURL, "")
	if err != nil {
		t.Fatal(err)
	}
	if got != explicitURL {
		t.Fatalf("configuredDatabaseURL() = %q, want %q", got, explicitURL)
	}
}

func TestConfiguredDatabaseURLRequiresCredentials(t *testing.T) {
	if _, err := configuredDatabaseURL("", ""); err == nil {
		t.Fatal("configuredDatabaseURL() error = nil, want missing-credentials error")
	}
}
