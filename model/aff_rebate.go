package model

import (
	"errors"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/aff_setting"

	"gorm.io/gorm"
)

// Rebate record states.
const (
	// AffRebateStatusFrozen is accruing inside the freeze window.
	AffRebateStatusFrozen = "frozen"
	// AffRebateStatusAvailable has been credited to the inviter's aff_quota.
	AffRebateStatusAvailable = "available"
	// AffRebateStatusReversed was fully clawed back after a usage reduction.
	AffRebateStatusReversed = "reversed"
	// AffRebateStatusCancelled was voided because the invitee is unusable.
	AffRebateStatusCancelled = "cancelled"
)

// affRebateSecondsPerDay is the day length used for local-day cap windows.
const affRebateSecondsPerDay int64 = 86400

// ErrAffRebateCursorConflict signals that another worker advanced the cursor for
// the same invitee, so this pass must not issue a second rebate.
var ErrAffRebateCursorConflict = errors.New("aff rebate cursor was advanced concurrently")

// ErrAffRebateInviterMissing signals that the inviter row disappeared before its
// rebate could be credited; the record stays frozen for the next pass to cancel.
var ErrAffRebateInviterMissing = errors.New("aff rebate inviter is missing")

// AffRebateCursor tracks how much of an invitee's used_quota has already been
// settled. One row per invitee; the unique index makes the initialisation
// idempotent across nodes.
type AffRebateCursor struct {
	Id        int `json:"id"`
	InviteeId int `json:"invitee_id" gorm:"uniqueIndex"`
	InviterId int `json:"inviter_id" gorm:"index"`
	// CountedUsedQuota is the invitee used_quota already converted into rebate
	// records. It only moves forward with a successful settlement.
	CountedUsedQuota int64 `json:"counted_used_quota" gorm:"type:bigint;not null;default:0"`
	// PendingReversalQuota holds rebate quota that must be clawed back but had
	// no frozen record left to reduce. It is deducted from later rebates.
	PendingReversalQuota int   `json:"pending_reversal_quota" gorm:"type:int;not null;default:0"`
	CreatedAt            int64 `json:"created_at"`
	UpdatedAt            int64 `json:"updated_at"`
}

// TableName pins the table name so a future rename of the struct cannot
// silently create a second table.
func (AffRebateCursor) TableName() string {
	return "aff_rebate_cursors"
}

// AffRebateRecord is one settled consumption delta and the rebate it produced.
// RebateQuota keeps the originally granted amount while ReversedQuota keeps the
// amount clawed back, so the pair stays auditable after a partial reversal.
type AffRebateRecord struct {
	Id           int    `json:"id"`
	InviterId    int    `json:"inviter_id" gorm:"index"`
	InviteeId    int    `json:"invitee_id" gorm:"index:idx_aff_rebate_invitee_time,priority:1"`
	Invitee      string `json:"invitee,omitempty" gorm:"-:all"`
	ConsumeQuota int64  `json:"consume_quota" gorm:"type:bigint;not null;default:0"`
	// Ratio is the integer percentage captured when the record was created, so
	// a later option change never rewrites history.
	Ratio         int    `json:"ratio" gorm:"type:int;not null;default:0"`
	RebateQuota   int    `json:"rebate_quota" gorm:"type:int;not null;default:0"`
	ReversedQuota int    `json:"reversed_quota" gorm:"type:int;not null;default:0"`
	Status        string `json:"status" gorm:"type:varchar(16);not null;default:'frozen';index"`
	AvailableAt   int64  `json:"available_at" gorm:"index"`
	CreatedAt     int64  `json:"created_at" gorm:"index:idx_aff_rebate_invitee_time,priority:2"`
	UpdatedAt     int64  `json:"updated_at"`
}

// TableName pins the table name of the rebate ledger.
func (AffRebateRecord) TableName() string {
	return "aff_rebate_records"
}

// AffRebateSettlementStats reports the work done by one settlement pass. It is
// returned for logging and for tests that assert idempotency.
type AffRebateSettlementStats struct {
	Scanned          int `json:"scanned"`
	RebatesCreated   int `json:"rebates_created"`
	ClawedBack       int `json:"clawed_back"`
	UnfrozenRecords  int `json:"unfrozen_records"`
	CancelledRecords int `json:"cancelled_records"`
	Skipped          int `json:"skipped"`
}

// EnsureAffRebateEnabledAt records the moment the rebate switch is turned on.
// Invitees that registered before it keep their historical consumption
// unrewarded. The write is a no-op once a timestamp exists, so restarts and
// repeated passes cannot move the boundary.
func EnsureAffRebateEnabledAt(now int64) (int64, error) {
	if !aff_setting.RebateEnabled() {
		return aff_setting.RebateEnabledAt(), nil
	}
	if current := aff_setting.RebateEnabledAt(); current > 0 {
		return current, nil
	}
	if now <= 0 {
		now = common.GetTimestamp()
	}
	if err := UpdateOption(aff_setting.OptionKeyRebateEnabledAt, strconv.FormatInt(now, 10)); err != nil {
		return aff_setting.RebateEnabledAt(), err
	}
	return aff_setting.RebateEnabledAt(), nil
}

// RunAffRebateSettlement performs one settlement pass: it unfreezes matured
// rebates and converts every invitee's newly consumed quota into frozen rebate
// records. It must run on a single node at a time; the caller owns that lock.
//
// The pass is idempotent: the cursor row is locked (and conditionally updated)
// so running it twice in a row issues no second rebate, and unfreezing uses a
// conditional status change so the inviter balance can only be credited once.
func RunAffRebateSettlement(now int64, batchSize int) (AffRebateSettlementStats, error) {
	stats := AffRebateSettlementStats{}
	if batchSize <= 0 {
		batchSize = 500
	}
	if now <= 0 {
		now = common.GetTimestamp()
	}
	// Rebates that already accrued keep maturing even while the master switch is
	// off; only new accrual is gated by the switch below.
	unfrozen, cancelled, err := unfreezeAffRebateRecords(now, batchSize)
	if err != nil {
		return stats, err
	}
	stats.UnfrozenRecords = unfrozen
	stats.CancelledRecords = cancelled
	if !aff_setting.RebateEnabled() {
		return stats, nil
	}
	ratio := aff_setting.RebateRatio()
	lastId := 0
	for {
		var invitees []User
		err := DB.Select("id", "inviter_id", "used_quota", "created_at").
			Where("inviter_id > 0 AND id > ?", lastId).
			Order("id").
			Limit(batchSize).
			Find(&invitees).Error
		if err != nil {
			return stats, err
		}
		if len(invitees) == 0 {
			return stats, nil
		}
		for i := range invitees {
			lastId = invitees[i].Id
			stats.Scanned++
			outcome, settleErr := settleAffRebateInvitee(invitees[i].Id, now, ratio)
			if settleErr != nil {
				if errors.Is(settleErr, ErrAffRebateCursorConflict) {
					stats.Skipped++
					continue
				}
				return stats, settleErr
			}
			switch outcome {
			case affRebateOutcomeCreated:
				stats.RebatesCreated++
			case affRebateOutcomeClawedBack:
				stats.ClawedBack++
			}
		}
		if len(invitees) < batchSize {
			return stats, nil
		}
	}
}

// affRebateOutcome describes what settling one invitee did.
type affRebateOutcome int

const (
	affRebateOutcomeNone affRebateOutcome = iota
	affRebateOutcomeCreated
	affRebateOutcomeClawedBack
)

// settleAffRebateInvitee settles one invitee inside a transaction. It returns
// the outcome so the caller can report how many rebates were created.
func settleAffRebateInvitee(inviteeId int, now int64, ratio int) (affRebateOutcome, error) {
	outcome := affRebateOutcomeNone
	err := DB.Transaction(func(tx *gorm.DB) error {
		var invitee User
		// The default scope excludes deleted invitees: their consumption stops
		// counting the moment the row is soft deleted.
		err := tx.Select("id", "inviter_id", "used_quota", "created_at").
			Where("id = ?", inviteeId).
			First(&invitee).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if invitee.InviterId <= 0 {
			return nil
		}

		var cursor AffRebateCursor
		loadErr := lockForUpdate(tx).Where("invitee_id = ?", invitee.Id).First(&cursor).Error
		switch {
		case errors.Is(loadErr, gorm.ErrRecordNotFound):
			cursor = AffRebateCursor{
				InviteeId: invitee.Id,
				InviterId: invitee.InviterId,
				// A soft-deleted invitee never gets a cursor; when the first
				// settlement happens after the switch was enabled, invitees that
				// already existed keep their history unrewarded.
				CreatedAt: now,
				UpdatedAt: now,
			}
			if !affRebateStartsFromZero(invitee.CreatedAt) {
				cursor.CountedUsedQuota = int64(invitee.UsedQuota)
			}
			if err := tx.Create(&cursor).Error; err != nil {
				return err
			}
		case loadErr != nil:
			return loadErr
		}
		if cursor.InviterId != invitee.InviterId {
			// The invitation relationship moved (for example after an admin
			// edit); the cursor must follow the current inviter.
			cursor.InviterId = invitee.InviterId
		}

		previousCounted := cursor.CountedUsedQuota
		delta := int64(invitee.UsedQuota) - previousCounted
		if delta == 0 {
			if cursor.InviterId != invitee.InviterId {
				return tx.Model(&AffRebateCursor{}).Where("id = ?", cursor.Id).
					Update("inviter_id", cursor.InviterId).Error
			}
			return nil
		}

		if delta > 0 {
			created, applyErr := applyAffRebateDelta(tx, &invitee, &cursor, delta, ratio, now)
			if applyErr != nil {
				return applyErr
			}
			if created {
				outcome = affRebateOutcomeCreated
			}
		} else {
			if applyErr := applyAffRebateClawback(tx, &invitee, &cursor, -delta, ratio, now); applyErr != nil {
				return applyErr
			}
			outcome = affRebateOutcomeClawedBack
		}

		// Conditional update: the rebate above must not commit if another worker
		// already moved the cursor from the value this pass started with.
		result := tx.Model(&AffRebateCursor{}).
			Where("id = ? AND counted_used_quota = ?", cursor.Id, previousCounted).
			Updates(map[string]any{
				"counted_used_quota":     cursor.CountedUsedQuota,
				"pending_reversal_quota": cursor.PendingReversalQuota,
				"inviter_id":             cursor.InviterId,
				"updated_at":             now,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrAffRebateCursorConflict
		}
		return nil
	})
	if err != nil {
		return affRebateOutcomeNone, err
	}
	return outcome, nil
}

// affRebateStartsFromZero reports whether the invitee registered after the
// rebate switch was enabled, in which case their whole consumption is eligible.
func affRebateStartsFromZero(inviteeCreatedAt int64) bool {
	enabledAt := aff_setting.RebateEnabledAt()
	if enabledAt <= 0 {
		// No boundary was recorded yet: settle only new consumption from now on
		// instead of paying out unknown history.
		return false
	}
	return inviteeCreatedAt >= enabledAt
}

// applyAffRebateDelta converts a positive used_quota delta into a frozen rebate
// record and leaves the cursor at the invitee's current used_quota.
func applyAffRebateDelta(tx *gorm.DB, invitee *User, cursor *AffRebateCursor, delta int64, ratio int, now int64) (bool, error) {
	// Either way the cursor ends at the observed used_quota, so consumption that
	// is not rewarded now is never paid retroactively.
	cursor.CountedUsedQuota = int64(invitee.UsedQuota)
	if ratio <= 0 {
		return false, nil
	}
	if aff_setting.RequirePaidInvitee() {
		paid, err := inviteeHasSuccessfulTopUp(tx, invitee.Id)
		if err != nil {
			return false, err
		}
		if !paid {
			// The invitee has not completed a successful top-up yet. Advancing
			// the cursor keeps the rule "consumption before the first payment is
			// never rewarded", which matches the freeze-and-review design: such
			// consumption must not be paid out with a delayed catch-up rebate.
			return false, nil
		}
	}
	rebate, clamp := common.QuotaFromFloatChecked(float64(delta) * float64(ratio) / aff_setting.RebateRatioScale)
	if clamp != nil {
		common.SysError(common.LogText("aff rebate quota conversion clamped: %s", clamp.Error()))
	}
	if rebate <= 0 {
		return false, nil
	}
	dailyCap := aff_setting.RebateDailyCapQuota()
	if dailyCap > 0 {
		generatedToday, err := sumAffRebateGeneratedToday(tx, invitee.InviterId, now)
		if err != nil {
			return false, err
		}
		remaining := int64(dailyCap) - generatedToday
		if remaining <= 0 {
			return false, nil
		}
		if int64(rebate) > remaining {
			// The part above the cap is forgone, not deferred, so the cap stays a
			// hard daily limit even when consumption spikes.
			rebate = int(remaining)
		}
	}
	// Reversal debt is repaid before any new rebate becomes withdrawable. It is
	// recorded as an already reversed part of this record, so the ledger keeps
	// rebate_quota = consume_quota * ratio and the repayment stays auditable.
	offset := 0
	if cursor.PendingReversalQuota > 0 {
		offset = min(cursor.PendingReversalQuota, rebate)
		cursor.PendingReversalQuota -= offset
	}
	record := AffRebateRecord{
		InviterId:     invitee.InviterId,
		InviteeId:     invitee.Id,
		ConsumeQuota:  delta,
		Ratio:         ratio,
		RebateQuota:   rebate,
		ReversedQuota: offset,
		Status:        AffRebateStatusFrozen,
		AvailableAt:   now + aff_setting.FreezeSeconds(),
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := tx.Create(&record).Error; err != nil {
		return false, err
	}
	return true, nil
}

// applyAffRebateClawback reduces frozen records for a negative used_quota
// delta. Available rebates are never touched and aff_quota never goes negative:
// whatever cannot be taken from frozen records becomes reversal debt on the
// cursor, which later rebates repay first.
func applyAffRebateClawback(tx *gorm.DB, invitee *User, cursor *AffRebateCursor, reduction int64, ratio int, now int64) error {
	cursor.CountedUsedQuota = int64(invitee.UsedQuota)
	if ratio <= 0 || reduction <= 0 {
		return nil
	}
	clawback, clamp := common.QuotaFromFloatChecked(float64(reduction) * float64(ratio) / aff_setting.RebateRatioScale)
	if clamp != nil {
		common.SysError(common.LogText("aff rebate clawback conversion clamped: %s", clamp.Error()))
	}
	if clawback <= 0 {
		return nil
	}
	remaining := clawback
	var records []AffRebateRecord
	// Newest first: the most recent rebate is the one most likely to belong to
	// the refunded request.
	err := lockForUpdate(tx).
		Where("invitee_id = ? AND status = ?", invitee.Id, AffRebateStatusFrozen).
		Order("created_at DESC, id DESC").
		Find(&records).Error
	if err != nil {
		return err
	}
	for i := range records {
		available := records[i].RebateQuota - records[i].ReversedQuota
		if available <= 0 {
			continue
		}
		take := min(available, remaining)
		reversedQuota := records[i].ReversedQuota + take
		status := AffRebateStatusFrozen
		if reversedQuota >= records[i].RebateQuota {
			status = AffRebateStatusReversed
		}
		result := tx.Model(&AffRebateRecord{}).
			Where("id = ? AND status = ? AND reversed_quota = ?", records[i].Id, AffRebateStatusFrozen, records[i].ReversedQuota).
			Updates(map[string]any{
				"reversed_quota": reversedQuota,
				"status":         status,
				"updated_at":     now,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			continue
		}
		remaining -= take
		if remaining <= 0 {
			break
		}
	}
	if remaining > 0 {
		cursor.PendingReversalQuota += remaining
	}
	return nil
}

// inviteeHasSuccessfulTopUp reports whether the invitee ever completed a top-up.
func inviteeHasSuccessfulTopUp(tx *gorm.DB, inviteeId int) (bool, error) {
	var count int64
	err := tx.Model(&TopUp{}).
		Where("user_id = ? AND status = ?", inviteeId, common.TopUpStatusSuccess).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// sumAffRebateGeneratedToday sums the rebate quota generated for an inviter in
// the current local day. Reversed and cancelled records stay in the sum because
// the cap limits how much a day can generate, not how much survives clawback.
func sumAffRebateGeneratedToday(tx *gorm.DB, inviterId int, now int64) (int64, error) {
	start, end := affRebateLocalDayRange(now)
	var total int64
	err := tx.Model(&AffRebateRecord{}).
		Where("inviter_id = ? AND created_at >= ? AND created_at < ?", inviterId, start, end).
		Select("COALESCE(SUM(rebate_quota), 0)").
		Scan(&total).Error
	return total, err
}

// affRebateLocalDayRange returns the [start, end) unix seconds of the local
// natural day containing now.
func affRebateLocalDayRange(now int64) (int64, int64) {
	local := time.Unix(now, 0).In(time.Local)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.Local).Unix()
	return start, start + affRebateSecondsPerDay
}

// unfreezeAffRebateRecords credits matured rebates. Records whose invitee is
// disabled or deleted are cancelled instead of credited.
func unfreezeAffRebateRecords(now int64, batchSize int) (int, int, error) {
	unfrozen := 0
	cancelled := 0
	lastId := 0
	for {
		var records []AffRebateRecord
		err := DB.Where("status = ? AND available_at <= ? AND id > ?", AffRebateStatusFrozen, now, lastId).
			Order("id").
			Limit(batchSize).
			Find(&records).Error
		if err != nil {
			return unfrozen, cancelled, err
		}
		if len(records) == 0 {
			return unfrozen, cancelled, nil
		}
		for i := range records {
			lastId = records[i].Id
			target, err := unfreezeAffRebateRecord(records[i].Id, now)
			if err != nil {
				return unfrozen, cancelled, err
			}
			switch target {
			case AffRebateStatusAvailable:
				unfrozen++
			case AffRebateStatusCancelled:
				cancelled++
			case AffRebateStatusFrozen:
				// Unchanged (transient failure); retry on the next pass without blocking newer rows.
			}
		}
	}
}

// unfreezeAffRebateRecord moves one record out of frozen and credits the inviter
// exactly once. It returns the resulting status.
func unfreezeAffRebateRecord(recordId int, now int64) (string, error) {
	finalStatus := AffRebateStatusFrozen
	err := DB.Transaction(func(tx *gorm.DB) error {
		var record AffRebateRecord
		err := lockForUpdate(tx).Where("id = ?", recordId).First(&record).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			finalStatus = AffRebateStatusCancelled
			return nil
		}
		if err != nil {
			return err
		}
		if record.Status != AffRebateStatusFrozen {
			finalStatus = record.Status
			return nil
		}
		inviteeStatus, inviteeExists, inviteeDeleted, err := affUserLifecycle(tx, record.InviteeId)
		if err != nil {
			return err
		}
		_, inviterExists, inviterDeleted, err := affUserLifecycle(tx, record.InviterId)
		if err != nil {
			return err
		}
		credit := record.RebateQuota - record.ReversedQuota
		target := AffRebateStatusAvailable
		switch {
		case !inviteeExists || inviteeDeleted || inviteeStatus != common.UserStatusEnabled:
			target = AffRebateStatusCancelled
		case !inviterExists || inviterDeleted:
			target = AffRebateStatusCancelled
		case credit <= 0:
			target = AffRebateStatusReversed
		}
		// Conditional status change: only one worker may credit this record.
		result := tx.Model(&AffRebateRecord{}).
			Where("id = ? AND status = ?", record.Id, AffRebateStatusFrozen).
			Updates(map[string]any{"status": target, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			finalStatus = AffRebateStatusFrozen
			return nil
		}
		if target == AffRebateStatusAvailable {
			credited := tx.Model(&User{}).
				Where("id = ?", record.InviterId).
				Updates(map[string]any{
					"aff_quota":   gorm.Expr("aff_quota + ?", credit),
					"aff_history": gorm.Expr("aff_history + ?", credit),
				})
			if credited.Error != nil {
				return credited.Error
			}
			if credited.RowsAffected != 1 {
				return ErrAffRebateInviterMissing
			}
		}
		finalStatus = target
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrAffRebateInviterMissing) {
			return AffRebateStatusFrozen, nil
		}
		return AffRebateStatusFrozen, err
	}
	return finalStatus, nil
}

// affUserLifecycle reads a user row including soft-deleted ones so the caller
// can tell "deleted" from "never existed".
func affUserLifecycle(tx *gorm.DB, userId int) (status int, exists bool, deleted bool, err error) {
	var user User
	query := tx.Unscoped().Select("id", "status", "deleted_at").Where("id = ?", userId).First(&user)
	if errors.Is(query.Error, gorm.ErrRecordNotFound) {
		return 0, false, false, nil
	}
	if query.Error != nil {
		return 0, false, false, query.Error
	}
	return user.Status, true, user.DeletedAt.Valid, nil
}

// ListAffRebateRecords returns one page of rebate records matching filter plus
// the total row count. Results are newest first.
func ListAffRebateRecords(filter AffRebateRecordFilter, pageSize int, offset int) ([]AffRebateRecord, int64, error) {
	query := DB.Model(&AffRebateRecord{})
	if filter.InviterId > 0 {
		query = query.Where("inviter_id = ?", filter.InviterId)
	}
	if filter.InviteeId > 0 {
		query = query.Where("invitee_id = ?", filter.InviteeId)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var records []AffRebateRecord
	err := query.Order("id DESC").Limit(pageSize).Offset(offset).Find(&records).Error
	if err != nil {
		return nil, 0, err
	}
	return records, total, nil
}

// AffRebateRecordFilter narrows a rebate record query.
type AffRebateRecordFilter struct {
	InviterId int
	InviteeId int
	Status    string
}

// SumAffRebateQuota sums a column of the inviter's records with the given
// statuses. The statuses are matched exactly; pass nil for all statuses.
func SumAffRebateQuota(inviterId int, column string, statuses []string) (int64, error) {
	if column != "rebate_quota" && column != "reversed_quota" {
		return 0, errors.New("unsupported aff rebate column")
	}
	query := DB.Model(&AffRebateRecord{}).Where("inviter_id = ?", inviterId)
	if len(statuses) > 0 {
		query = query.Where("status IN ?", statuses)
	}
	var total int64
	err := query.Select("COALESCE(SUM(" + column + "), 0)").Scan(&total).Error
	return total, err
}

// CountAffInvitees counts the inviter's invitees.
func CountAffInvitees(inviterId int) (int64, error) {
	var total int64
	err := DB.Model(&User{}).Where("inviter_id = ?", inviterId).Count(&total).Error
	return total, err
}

// CountAffInviteesWithRebate counts how many invitees ever produced a rebate.
func CountAffInviteesWithRebate(inviterId int) (int64, error) {
	var total int64
	err := DB.Model(&AffRebateRecord{}).
		Where("inviter_id = ?", inviterId).
		Distinct("invitee_id").
		Count(&total).Error
	return total, err
}

// AffInviteeSummary is one masked invitee row of the invitation page.
type AffInviteeSummary struct {
	InviteeId      int    `json:"invitee_id"`
	Username       string `json:"username"`
	CreatedAt      int64  `json:"created_at"`
	RebateQuota    int64  `json:"rebate_quota"`
	FrozenQuota    int64  `json:"frozen_quota"`
	AvailableQuota int64  `json:"available_quota"`
}

// ListAffInvitees returns one page of the inviter's invitees with the rebate
// each of them produced. Usernames are masked in the controller, not here.
func ListAffInvitees(inviterId int, pageSize int, offset int) ([]AffInviteeSummary, int64, error) {
	var total int64
	baseQuery := DB.Model(&User{}).Where("inviter_id = ?", inviterId)
	if err := baseQuery.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var invitees []User
	err := baseQuery.Select("id", "username", "created_at").
		Order("id DESC").
		Limit(pageSize).
		Offset(offset).
		Find(&invitees).Error
	if err != nil {
		return nil, 0, err
	}
	summaries := make([]AffInviteeSummary, 0, len(invitees))
	if len(invitees) == 0 {
		return summaries, total, nil
	}
	inviteeIds := make([]int, 0, len(invitees))
	for i := range invitees {
		inviteeIds = append(inviteeIds, invitees[i].Id)
	}
	type rebateSum struct {
		InviteeId int
		Net       int64
		Frozen    int64
		Available int64
	}
	var sums []rebateSum
	err = DB.Model(&AffRebateRecord{}).
		Select("invitee_id, COALESCE(SUM(rebate_quota - reversed_quota), 0) AS net, "+
			"COALESCE(SUM(CASE WHEN status = ? THEN rebate_quota - reversed_quota ELSE 0 END), 0) AS frozen, "+
			"COALESCE(SUM(CASE WHEN status = ? THEN rebate_quota - reversed_quota ELSE 0 END), 0) AS available",
			AffRebateStatusFrozen, AffRebateStatusAvailable).
		Where("inviter_id = ? AND invitee_id IN ?", inviterId, inviteeIds).
		Group("invitee_id").
		Scan(&sums).Error
	if err != nil {
		return nil, 0, err
	}
	sumByInvitee := make(map[int]rebateSum, len(sums))
	for i := range sums {
		sumByInvitee[sums[i].InviteeId] = sums[i]
	}
	for i := range invitees {
		sum := sumByInvitee[invitees[i].Id]
		summaries = append(summaries, AffInviteeSummary{
			InviteeId:      invitees[i].Id,
			Username:       invitees[i].Username,
			CreatedAt:      invitees[i].CreatedAt,
			RebateQuota:    sum.Net,
			FrozenQuota:    sum.Frozen,
			AvailableQuota: sum.Available,
		})
	}
	return summaries, total, nil
}
