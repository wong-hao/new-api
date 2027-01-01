package model

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestExternalIdentityClaimEnforcesSingleOwnerAtomically(t *testing.T) {
	truncateTables(t)

	first := User{Username: "telegram-owner-one", Password: "password", AffCode: "telegram-owner-one"}
	second := User{Username: "telegram-owner-two", Password: "password", AffCode: "telegram-owner-two"}
	require.NoError(t, DB.Create(&first).Error)
	require.NoError(t, DB.Create(&second).Error)

	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		return ClaimExternalIdentityWithTx(tx, ExternalIdentityProviderTelegram, "telegram-123", first.Id)
	}))
	err := DB.Transaction(func(tx *gorm.DB) error {
		return ClaimExternalIdentityWithTx(tx, ExternalIdentityProviderTelegram, "telegram-123", second.Id)
	})
	assert.ErrorIs(t, err, ErrExternalIdentityAlreadyClaimed)

	err = DB.Transaction(func(tx *gorm.DB) error {
		return ClaimExternalIdentityWithTx(tx, ExternalIdentityProviderTelegram, "telegram-456", first.Id)
	})
	assert.ErrorIs(t, err, ErrExternalIdentityAlreadyClaimed)

	var claims []ExternalIdentityClaim
	require.NoError(t, DB.Find(&claims).Error)
	require.Len(t, claims, 1)
	assert.Equal(t, first.Id, claims[0].UserId)
	assert.Equal(t, "telegram-123", claims[0].Subject)

	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		return ReleaseExternalIdentityWithTx(tx, ExternalIdentityProviderTelegram, first.Id)
	}))
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		return ClaimExternalIdentityWithTx(tx, ExternalIdentityProviderTelegram, "telegram-123", second.Id)
	}))
}

func TestClearTelegramBindingReleasesIdentityClaim(t *testing.T) {
	truncateTables(t)

	user := User{Username: "telegram-unbind", Password: "password", TelegramId: "telegram-unbind-id"}
	require.NoError(t, DB.Create(&user).Error)
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		return ClaimExternalIdentityWithTx(tx, ExternalIdentityProviderTelegram, user.TelegramId, user.Id)
	}))

	require.NoError(t, user.ClearBinding(ExternalIdentityProviderTelegram))
	assert.Empty(t, user.TelegramId)

	var count int64
	require.NoError(t, DB.Model(&ExternalIdentityClaim{}).Where("user_id = ?", user.Id).Count(&count).Error)
	assert.Zero(t, count)
}

func TestInitializeExternalIdentityClaimsIsIdempotent(t *testing.T) {
	truncateTables(t)

	user := User{Username: "telegram-legacy", Password: "password", TelegramId: "telegram-legacy-id"}
	require.NoError(t, DB.Create(&user).Error)
	require.NoError(t, InitializeExternalIdentityClaims())
	require.NoError(t, InitializeExternalIdentityClaims())

	var claim ExternalIdentityClaim
	require.NoError(t, DB.Where("provider = ? AND subject = ?", ExternalIdentityProviderTelegram, user.TelegramId).
		First(&claim).Error)
	assert.Equal(t, user.Id, claim.UserId)
}

func TestInitializeExternalIdentityClaimsRejectsAmbiguousLegacyBindings(t *testing.T) {
	truncateTables(t)

	first := User{Username: "telegram-legacy-one", Password: "password", TelegramId: "duplicate-telegram-id", AffCode: "telegram-legacy-one"}
	second := User{Username: "telegram-legacy-two", Password: "password", TelegramId: "duplicate-telegram-id", AffCode: "telegram-legacy-two"}
	require.NoError(t, DB.Create(&first).Error)
	require.NoError(t, DB.Create(&second).Error)

	err := InitializeExternalIdentityClaims()
	assert.ErrorIs(t, err, ErrExternalIdentityAlreadyClaimed)

	var count int64
	require.NoError(t, DB.Model(&ExternalIdentityClaim{}).Count(&count).Error)
	assert.Zero(t, count)
}

// TestCASPrincipalOwnershipDatabaseMatrix runs the CAS principal lock and the
// asserted-group option write against each supported database: a principal
// another account holds is refused, a free one is written, clearing always
// succeeds, a group entry is added once with the default group's ratio, and a
// disabled same-named account comes back unbound from the principal claim.
func TestCASPrincipalOwnershipDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(filepath.Join(t.TempDir(), "cas-principal.db"))
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				driver = postgres.Open(dsn)
			}
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			previousDB, previousType := DB, common.MainDatabaseType()
			previousRatios := ratio_setting.GroupRatio2JSONString()
			common.OptionMapRWMutex.Lock()
			previousOptionMap := common.OptionMap
			common.OptionMap = map[string]string{}
			common.OptionMapRWMutex.Unlock()
			DB = db
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			initCol()
			t.Cleanup(func() {
				DB = previousDB
				common.SetMainDatabaseType(previousType)
				initCol()
				common.OptionMapRWMutex.Lock()
				common.OptionMap = previousOptionMap
				common.OptionMapRWMutex.Unlock()
				assert.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(previousRatios))
				assert.NoError(t, db.Migrator().DropTable(&User{}, &Option{}, &SystemTask{}))
				assert.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.AutoMigrate(&User{}, &Option{}, &SystemTask{}))
			var version string
			versionQuery := "SELECT version()"
			if dialect == "sqlite" {
				versionQuery = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
			t.Logf("database version: %s", version)

			holder := User{Username: "principal-holder", Password: "password", AffCode: "principal-holder"}
			other := User{Username: "principal-other", Password: "password", AffCode: "principal-other"}
			require.NoError(t, db.Create(&holder).Error)
			require.NoError(t, db.Create(&other).Error)

			require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
				return SetCASIDWithTx(tx, holder.Id, "20210001")
			}))
			err = db.Transaction(func(tx *gorm.DB) error {
				return SetCASIDWithTx(tx, other.Id, "20210001")
			})
			assert.ErrorIs(t, err, ErrExternalIdentityAlreadyClaimed)
			var otherReloaded, holderReloaded User
			require.NoError(t, db.First(&otherReloaded, other.Id).Error)
			assert.Empty(t, otherReloaded.CasId)

			require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
				return SetCASIDWithTx(tx, holder.Id, "")
			}))
			require.NoError(t, db.First(&holderReloaded, holder.Id).Error)
			assert.Empty(t, holderReloaded.CasId)

			require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default": 1.5}`))
			added, err := EnsureGroupRatioEntry("示例学院")
			require.NoError(t, err)
			assert.True(t, added)
			assert.Equal(t, 1.5, ratio_setting.GetGroupRatio("示例学院"))
			added, err = EnsureGroupRatioEntry("示例学院")
			require.NoError(t, err)
			assert.False(t, added)

			disabled := User{Username: "20220002", Password: "password", Status: common.UserStatusDisabled, AffCode: "principal-disabled"}
			require.NoError(t, db.Create(&disabled).Error)
			claimed, err := ClaimByPrincipal(ClaimPrincipal{Column: "cas_id", Principal: "20220002", Username: "20220002"})
			require.NoError(t, err)
			require.NotNil(t, claimed)
			assert.Equal(t, disabled.Id, claimed.Id)
			assert.Empty(t, claimed.CasId)

			// SQLite serializes writers in the engine itself, so the race
			// below is what the explicit principal lock exists for.
			if dialect == "sqlite" {
				return
			}
			// Two transactions bind one principal to two accounts at once:
			// the second writer has to wait on the principal lock until the
			// first commits, and then sees the binding taken, so exactly one
			// account ends up holding the principal.
			first := User{Username: "principal-race-one", Password: "password", AffCode: "principal-race-one"}
			second := User{Username: "principal-race-two", Password: "password", AffCode: "principal-race-two"}
			require.NoError(t, db.Create(&first).Error)
			require.NoError(t, db.Create(&second).Error)
			started := make(chan struct{})
			concurrent := make(chan error, 1)
			go func() {
				close(started)
				concurrent <- db.Transaction(func(tx *gorm.DB) error {
					return SetCASIDWithTx(tx, second.Id, "20230003")
				})
			}()
			firstErr := db.Transaction(func(tx *gorm.DB) error {
				if err := EnsureCASIDAvailableWithTx(tx, "20230003", first.Id); err != nil {
					return err
				}
				<-started
				return tx.Model(&User{}).Where("id = ?", first.Id).Update("cas_id", "20230003").Error
			})
			secondErr := <-concurrent
			assert.NotEqual(t, firstErr == nil, secondErr == nil,
				"exactly one of the two writers must win: first=%v second=%v", firstErr, secondErr)
			var owners int64
			require.NoError(t, db.Model(&User{}).Where("cas_id = ?", "20230003").Count(&owners).Error)
			assert.EqualValues(t, 1, owners)
		})
	}
}
