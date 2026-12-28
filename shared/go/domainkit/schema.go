package domainkit

import _ "embed"

// BaseMigration is the standard platform schema each domain service applies
// as its own 00001 migration (kept byte-identical; services test equality).
//
//go:embed schema/00001_platform.sql
var BaseMigration string

// PasswordlessMigration replaces passwords with one-time codes. Each service
// that uses Accounts for sign-in applies it byte-identical under its own number.
//
//go:embed schema/passwordless.sql
var PasswordlessMigration string
