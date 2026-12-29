package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupSubscriptionConcurrencyTestDB installs a dedicated database and confirms
// the payment compliance step the admin endpoints require.
func setupSubscriptionConcurrencyTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	previousDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = previousDB })
	require.NoError(t, db.AutoMigrate(&model.SubscriptionPlan{}))

	payment := operation_setting.GetPaymentSetting()
	previousConfirmed, previousVersion := payment.ComplianceConfirmed, payment.ComplianceTermsVersion
	payment.ComplianceConfirmed = true
	payment.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
	t.Cleanup(func() {
		payment.ComplianceConfirmed = previousConfirmed
		payment.ComplianceTermsVersion = previousVersion
	})

	gin.SetMode(gin.TestMode)
	return db
}

func performAdminUpdateSubscriptionPlan(t *testing.T, planId int, body string) *httptest.ResponseRecorder {
	t.Helper()

	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(http.MethodPut, "/api/subscription/admin/plans/"+strconv.Itoa(planId), bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	context.Request = request
	context.Params = gin.Params{{Key: "id", Value: strconv.Itoa(planId)}}

	AdminUpdateSubscriptionPlan(context)
	return recorder
}

// TestAdminUpdateSubscriptionPlanPersistsZeroMaxConcurrency pins the admin write
// path of max_concurrency: turning a concurrency plan back into a plain plan
// (max_concurrency=0) must actually reach the database. GORM's Updates(struct)
// silently skips zero values, so this only works through the explicit map.
func TestAdminUpdateSubscriptionPlanPersistsZeroMaxConcurrency(t *testing.T) {
	db := setupSubscriptionConcurrencyTestDB(t)

	plan := &model.SubscriptionPlan{
		Title:          "qa-day-pass",
		DurationUnit:   model.SubscriptionDurationDay,
		DurationValue:  1,
		Enabled:        true,
		MaxConcurrency: 20,
	}
	require.NoError(t, db.Create(plan).Error)

	recorder := performAdminUpdateSubscriptionPlan(t, plan.Id,
		`{"plan":{"title":"qa-day-pass","max_concurrency":0,"duration_unit":"day","duration_value":1,"enabled":true}}`)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	stored := model.SubscriptionPlan{}
	require.NoError(t, db.First(&stored, plan.Id).Error)
	assert.Zero(t, stored.MaxConcurrency,
		"max_concurrency=0 must be written; Updates(struct) would have swallowed it")
}

// TestAdminUpdateSubscriptionPlanPersistsRaisedMaxConcurrency pins the opposite
// direction, so a plain plan can still become a concurrency plan.
func TestAdminUpdateSubscriptionPlanPersistsRaisedMaxConcurrency(t *testing.T) {
	db := setupSubscriptionConcurrencyTestDB(t)

	plan := &model.SubscriptionPlan{
		Title:         "qa-plain-plan",
		DurationUnit:  model.SubscriptionDurationDay,
		DurationValue: 1,
		Enabled:       true,
	}
	require.NoError(t, db.Create(plan).Error)

	recorder := performAdminUpdateSubscriptionPlan(t, plan.Id,
		`{"plan":{"title":"qa-plain-plan","max_concurrency":3,"duration_unit":"day","duration_value":1,"enabled":true}}`)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	stored := model.SubscriptionPlan{}
	require.NoError(t, db.First(&stored, plan.Id).Error)
	assert.Equal(t, 3, stored.MaxConcurrency)
}

// TestAdminUpdateSubscriptionPlanRejectsNegativeMaxConcurrency pins the guard
// against a negative allowance, which would otherwise be stored as-is.
func TestAdminUpdateSubscriptionPlanRejectsNegativeMaxConcurrency(t *testing.T) {
	db := setupSubscriptionConcurrencyTestDB(t)

	plan := &model.SubscriptionPlan{
		Title:          "qa-day-pass",
		DurationUnit:   model.SubscriptionDurationDay,
		DurationValue:  1,
		Enabled:        true,
		MaxConcurrency: 5,
	}
	require.NoError(t, db.Create(plan).Error)

	recorder := performAdminUpdateSubscriptionPlan(t, plan.Id,
		`{"plan":{"title":"qa-day-pass","max_concurrency":-1,"duration_unit":"day","duration_value":1,"enabled":true}}`)
	// This API reports business errors as HTTP 200 with success=false.
	assert.Contains(t, recorder.Body.String(), `"success":false`, recorder.Body.String())
	assert.Contains(t, recorder.Body.String(), "Concurrency limit cannot be negative")

	stored := model.SubscriptionPlan{}
	require.NoError(t, db.First(&stored, plan.Id).Error)
	assert.Equal(t, 5, stored.MaxConcurrency, "a rejected update must not touch the stored plan")
}
