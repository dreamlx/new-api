package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/QuantumNous/new-api/common"
)

func openLegacyUsersDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	// Pre-feature users shape: no external_user_id column at all.
	require.NoError(t, db.Exec(`CREATE TABLE users (id integer PRIMARY KEY, username text)`).Error)
	return db
}

func TestEnsureExternalUserIdColumnSQLiteAddsMissingColumn(t *testing.T) {
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	t.Cleanup(func() { common.SetMainDatabaseType("") })

	db := openLegacyUsersDB(t)
	require.NoError(t, ensureExternalUserIdColumnSQLite(db))
	require.True(t, db.Migrator().HasColumn(&User{}, "external_user_id"))

	// Idempotent: second run must be a no-op.
	require.NoError(t, ensureExternalUserIdColumnSQLite(db))
}

func TestEnsureExternalUserIdColumnSQLiteNoopsWhenColumnExists(t *testing.T) {
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	t.Cleanup(func() { common.SetMainDatabaseType("") })

	db := openLegacyUsersDB(t)
	require.NoError(t, db.Exec(`ALTER TABLE users ADD COLUMN external_user_id varchar(100)`).Error)
	require.NoError(t, ensureExternalUserIdColumnSQLite(db))
	require.True(t, db.Migrator().HasColumn(&User{}, "external_user_id"))
}

func TestEnsureExternalUserIdColumnSQLiteSkipsNonSQLite(t *testing.T) {
	common.SetMainDatabaseType(common.DatabaseTypePostgreSQL)
	t.Cleanup(func() { common.SetMainDatabaseType("") })

	db := openLegacyUsersDB(t)
	require.NoError(t, ensureExternalUserIdColumnSQLite(db))
	require.False(t, db.Migrator().HasColumn(&User{}, "external_user_id"))
}
