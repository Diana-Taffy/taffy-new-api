package model

import (
	"errors"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// Rebinding errors. They are message keys: the console translates the English text.
var (
	ErrAffInviterUserNotFound error = common.NewMessage("User does not exist")
	ErrAffInviterInvalid      error = common.NewMessage("The selected inviter does not exist or is disabled")
	ErrAffInviterSelf         error = common.NewMessage("A user cannot be their own inviter")
)

// RebindAffInviter points a user at another inviter, or clears the relation when
// inviterId is zero. It returns the previous inviter id so the caller can audit
// the change.
//
// The settlement cursor follows the new inviter but its counted usage is raised
// to the invitee's current used_quota first: the new inviter must not be paid for
// consumption that happened before the rebind. Rebate records that already exist
// keep their original inviter — commission already booked is never re-attributed.
func RebindAffInviter(userId int, inviterId int) (int, error) {
	if userId <= 0 {
		return 0, ErrAffInviterUserNotFound
	}
	oldInviterId := 0
	err := DB.Transaction(func(tx *gorm.DB) error {
		var invitee User
		err := lockForUpdate(tx).Where("id = ?", userId).First(&invitee).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAffInviterUserNotFound
		}
		if err != nil {
			return err
		}

		if inviterId != 0 {
			if inviterId == userId {
				return ErrAffInviterSelf
			}
			var inviter User
			err := tx.Where("id = ?", inviterId).First(&inviter).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrAffInviterInvalid
			}
			if err != nil {
				return err
			}
			if inviter.Status != common.UserStatusEnabled {
				return ErrAffInviterInvalid
			}
		}

		oldInviterId = invitee.InviterId
		if oldInviterId == inviterId {
			// Nothing to change; leave the cursor untouched as well.
			return nil
		}

		if err := tx.Model(&User{}).Where("id = ?", userId).Update("inviter_id", inviterId).Error; err != nil {
			return err
		}

		// No cursor means the invitee never produced a rebate yet; one is created
		// by the first settlement, which will use the new inviter.
		// pending_reversal_quota is deliberately not in the map: it still has to be
		// clawed back from the invitee's future rebates, whoever earns them now.
		cursor := tx.Model(&AffRebateCursor{}).
			Where("invitee_id = ?", userId).
			Updates(map[string]any{
				"inviter_id":         inviterId,
				"counted_used_quota": invitee.UsedQuota,
				"updated_at":         common.GetTimestamp(),
			})
		if cursor.Error != nil {
			return cursor.Error
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return oldInviterId, nil
}
