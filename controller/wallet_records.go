package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// GetUserWalletRecords returns the signed-in user's unified recharge history
// across online payments, redemption codes, and administrator quota adjustments.
func GetUserWalletRecords(c *gin.Context) {
	userId := c.GetInt("id")
	pageInfo := common.GetPageQuery(c)
	page := pageInfo.GetPage()
	if page < 1 {
		page = 1
	}
	pageSize := pageInfo.GetPageSize()
	if pageSize <= 0 {
		pageSize = 10
	}
	if pageSize > 100 {
		pageSize = 100
	}
	source := model.NormalizeWalletRecordSource(c.DefaultQuery("source", model.WalletRecordSourceAll))

	items, total, err := model.GetUserWalletRechargeRecords(userId, source, page, pageSize)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	common.ApiSuccess(c, gin.H{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}
