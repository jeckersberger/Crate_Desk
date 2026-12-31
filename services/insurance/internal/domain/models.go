package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// MaxAmount limits amounts to 100 Mrd. Euro in cents, far below the exact integer range of JavaScript.
const MaxAmount int64 = 10_000_000_000_000

// ExpiryWarningDays is the period in which a policy counts as expiring soon.
const ExpiryWarningDays = 90

const dateLayout = "2006-01-02"

// CoverageTypes lists the policy types a user can choose.
var CoverageTypes = map[string]bool{
	"all_risk": true, "liability": true, "equipment": true, "transport": true,
	"vehicle": true, "workers_comp": true, "other": true,
}

// InsurancePolicy holds one contract. Amounts are cents, Premium is the yearly premium.
type InsurancePolicy struct {
	ID             uuid.UUID `json:"id"`
	TenantID       uuid.UUID `json:"tenant_id"`
	Name           string    `json:"name"`
	Provider       string    `json:"provider"`
	PolicyNumber   string    `json:"policy_number"`
	CoverageType   string    `json:"coverage_type"`
	CoverageAmount int64     `json:"coverage_amount"`
	Deductible     int64     `json:"deductible"`
	Premium        int64     `json:"premium"`
	StartDate      *string   `json:"start_date,omitempty"`
	EndDate        *string   `json:"end_date,omitempty"`
	IsActive       bool      `json:"is_active"`
	Notes          string    `json:"notes"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Validate normalizes text and checks all rules that do not need the database.
func (p *InsurancePolicy) Validate() error {
	p.Name, p.Provider = strings.TrimSpace(p.Name), strings.TrimSpace(p.Provider)
	p.PolicyNumber, p.Notes = strings.TrimSpace(p.PolicyNumber), strings.TrimSpace(p.Notes)
	p.StartDate, p.EndDate = emptyToNil(p.StartDate), emptyToNil(p.EndDate)
	if p.Name == "" {
		return Invalid("Bezeichnung ist erforderlich")
	}
	if tooLong(p.Name, 255) || tooLong(p.Provider, 255) || tooLong(p.PolicyNumber, 100) || tooLong(p.CoverageType, 100) {
		return Invalid("Bezeichnung, Versicherer oder Policennummer ist zu lang")
	}
	if !validAmounts(p.CoverageAmount, p.Deductible, p.Premium) {
		return Invalid("Beträge müssen zwischen 0 und 100 Mrd. Euro liegen")
	}
	if !validDate(p.StartDate) || !validDate(p.EndDate) {
		return Invalid("Beginn und Ende müssen gültige Datumsangaben sein (JJJJ-MM-TT)")
	}
	if p.StartDate != nil && p.EndDate != nil && *p.EndDate < *p.StartDate {
		return Invalid("Das Ende der Laufzeit darf nicht vor dem Beginn liegen")
	}
	return nil
}

// InsuredEquipment assigns a device to a policy. EquipmentName is the name at assignment time.
type InsuredEquipment struct {
	ID            uuid.UUID `json:"id"`
	PolicyID      uuid.UUID `json:"policy_id"`
	TenantID      uuid.UUID `json:"tenant_id"`
	EquipmentID   uuid.UUID `json:"equipment_id"`
	EquipmentName string    `json:"equipment_name"`
	InsuredValue  int64     `json:"insured_value"`
	AddedAt       time.Time `json:"added_at"`
}

// Summary holds the totals of one tenant. Amounts are cents.
type Summary struct {
	PoliciesTotal       int64 `json:"policies_total"`
	PoliciesActive      int64 `json:"policies_active"`
	PoliciesExpiring    int64 `json:"policies_expiring"`
	PoliciesExpired     int64 `json:"policies_expired"`
	AnnualPremium       int64 `json:"annual_premium"`
	InsuredEquipment    int64 `json:"insured_equipment"`
	ClaimsOpen          int64 `json:"claims_open"`
	ClaimsReported      int64 `json:"claims_reported"`
	ClaimsThisYear      int64 `json:"claims_this_year"`
	DamageThisYear      int64 `json:"damage_this_year"`
	ApprovedOutstanding int64 `json:"approved_outstanding"`
	PaidThisYear        int64 `json:"paid_this_year"`
}

type PolicyFilter struct {
	Page    int
	PerPage int
}

type EquipmentFilter struct {
	Page    int
	PerPage int
}

type ClaimFilter struct {
	Page     int
	PerPage  int
	PolicyID *uuid.UUID
	Status   string
}

func emptyToNil(value *string) *string {
	if value == nil || *value == "" {
		return nil
	}
	return value
}

func tooLong(value string, limit int) bool { return utf8.RuneCountInString(value) > limit }

// ValidAmount checks a single amount in cents.
func ValidAmount(value int64) bool { return value >= 0 && value <= MaxAmount }

func validAmounts(values ...int64) bool {
	for _, value := range values {
		if !ValidAmount(value) {
			return false
		}
	}
	return true
}

func validDate(value *string) bool {
	if value == nil {
		return true
	}
	parsed, err := time.Parse(dateLayout, *value)
	return err == nil && parsed.Year() >= 1900
}
