package controller

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	payment "github.com/QuantumNous/new-api/service/payment"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/shopspring/decimal"
	"github.com/smartwalle/alipay/v3"
)

func GetTopUpInfo(c *gin.Context) {
	complianceConfirmed := operation_setting.IsPaymentComplianceConfirmed()

	// 获取支付方式
	payMethods := operation_setting.PayMethods
	if !complianceConfirmed {
		payMethods = []map[string]string{}
	}

	// 如果启用了 Stripe 支付，添加到支付方法列表
	if isStripeTopUpEnabled() {
		// 检查是否已经包含 Stripe
		hasStripe := false
		for _, method := range payMethods {
			if method["type"] == "stripe" {
				hasStripe = true
				break
			}
		}

		if !hasStripe {
			stripeMethod := map[string]string{
				"name":      "Stripe",
				"type":      "stripe",
				"color":     "#635BFF",
				"min_topup": strconv.Itoa(setting.StripeMinTopUp),
			}
			payMethods = append(payMethods, stripeMethod)
		}
	}

	// Waffo Pancake is displayed above the standard Waffo gateway.
	enableWaffoPancake := isWaffoPancakeTopUpEnabled()
	if enableWaffoPancake {
		hasWaffoPancake := false
		for _, method := range payMethods {
			if method["type"] == model.PaymentMethodWaffoPancake {
				hasWaffoPancake = true
				break
			}
		}

		if !hasWaffoPancake {
			payMethods = append(payMethods, map[string]string{
				"name":      "Waffo Pancake",
				"type":      model.PaymentMethodWaffoPancake,
				"color":     "#F97316",
				"min_topup": strconv.Itoa(setting.WaffoPancakeMinTopUp),
			})
		}
	}

	// 如果启用了 Waffo 支付，添加到支付方法列表
	enableWaffo := isWaffoTopUpEnabled()
	if enableWaffo {
		hasWaffo := false
		for _, method := range payMethods {
			if method["type"] == model.PaymentMethodWaffo {
				hasWaffo = true
				break
			}
		}

		if !hasWaffo {
			waffoMethod := map[string]string{
				"name":      "Waffo (Global Payment)",
				"type":      model.PaymentMethodWaffo,
				"color":     "#3B82F6",
				"min_topup": strconv.Itoa(setting.WaffoMinTopUp),
			}
			payMethods = append(payMethods, waffoMethod)
		}
	}

	// 如果启用了 PayPal 支付，添加到支付方法列表
	if isPayPalTopUpEnabled() {
		hasPayPal := false
		for _, method := range payMethods {
			if method["type"] == "paypal" {
				hasPayPal = true
				break
			}
		}

		if !hasPayPal {
			paypalMethod := map[string]string{
				"name":      "PayPal",
				"type":      "paypal",
				"color":     "rgba(var(--semi-blue-6), 1)",
				"min_topup": strconv.Itoa(setting.PayPalMinTopUp),
			}
			payMethods = append(payMethods, paypalMethod)
		}
	}

	data := gin.H{
		"enable_online_topup":              isEpayTopUpEnabled(),
		"enable_stripe_topup":              isStripeTopUpEnabled(),
		"enable_creem_topup":               isCreemTopUpEnabled(),
		"enable_waffo_topup":               enableWaffo,
		"enable_waffo_pancake_topup":       enableWaffoPancake,
		"enable_paypal_topup":              isPayPalTopUpEnabled(),
		"enable_alipay_topup":              isAlipayTopUpEnabled(),
		"enable_wxpay_topup":               isWxpayTopUpEnabled(),
		"enable_redemption":                complianceConfirmed,
		"payment_compliance_confirmed":     complianceConfirmed,
		"payment_compliance_terms_version": operation_setting.CurrentComplianceTermsVersion,
		"waffo_pay_methods": func() any {
			if enableWaffo {
				return setting.GetWaffoPayMethods()
			}
			return nil
		}(),
		"creem_products":          setting.CreemProducts,
		"pay_methods":             payMethods,
		"min_topup":               operation_setting.MinTopUp,
		"stripe_min_topup":        setting.StripeMinTopUp,
		"waffo_min_topup":         setting.WaffoMinTopUp,
		"waffo_pancake_min_topup": setting.WaffoPancakeMinTopUp,
		"paypal_min_topup":        setting.PayPalMinTopUp,
		"alipay_min_topup":        setting.AlipayMinTopUp,
		"wxpay_min_topup":         setting.WxpayMinTopUp,
		"amount_options":          operation_setting.GetPaymentSetting().AmountOptions,
		"discount":                operation_setting.GetPaymentSetting().AmountDiscount,
		"topup_link":              common.TopUpLink,
	}
	common.ApiSuccess(c, data)
}

type EpayRequest struct {
	Amount        int64  `json:"amount"`
	PaymentMethod string `json:"payment_method"`
}

type AmountRequest struct {
	Amount        int64  `json:"amount"`
	PaymentMethod string `json:"payment_method"`
}

func GetEpayClient() *epay.Client {
	if operation_setting.PayAddress == "" || operation_setting.EpayId == "" {
		return nil
	}
	config := &epay.Config{
		PartnerID: operation_setting.EpayId,
		Key:       operation_setting.EpayKey,
	}
	if paymentSetting := operation_setting.GetPaymentSetting(); paymentSetting.EpaySignType == operation_setting.EpaySignTypeRSA {
		config.SignType = epay.SignTypeRSA
		config.MerchantPrivateKey = paymentSetting.EpayMerchantPrivateKey
		config.PlatformPublicKey = paymentSetting.EpayPlatformPublicKey
	} else if operation_setting.EpayKey == "" {
		return nil
	}
	withUrl, err := epay.NewClient(config, operation_setting.PayAddress)
	if err != nil {
		return nil
	}
	return withUrl
}

func epayCallbackPartnerMatches(client *epay.Client, params map[string]string) bool {
	if client == nil || client.Config == nil {
		return false
	}
	if !strings.EqualFold(client.Config.SignType, epay.SignTypeRSA) {
		return true
	}
	expectedPID := client.Config.PartnerID
	if strings.TrimSpace(expectedPID) == "" {
		return false
	}
	return params["pid"] == expectedPID
}

func getPayMoney(amount int64, group string) float64 {
	dAmount := decimal.NewFromInt(amount)
	// 充值金额以“展示类型”为准：
	// - USD/CNY: 前端传 amount 为金额单位；TOKENS: 前端传 tokens，需要换成 USD 金额
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		dQuotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)
		dAmount = dAmount.Div(dQuotaPerUnit)
	}

	topupGroupRatio := common.GetTopupGroupRatio(group)
	if topupGroupRatio == 0 {
		topupGroupRatio = 1
	}

	dTopupGroupRatio := decimal.NewFromFloat(topupGroupRatio)
	dPrice := decimal.NewFromFloat(operation_setting.Price)
	// apply optional preset discount by the original request amount (if configured), default 1.0
	discount := 1.0
	if ds, ok := operation_setting.GetPaymentSetting().AmountDiscount[int(amount)]; ok {
		if ds > 0 {
			discount = ds
		}
	}
	dDiscount := decimal.NewFromFloat(discount)

	payMoney := dAmount.Mul(dPrice).Mul(dTopupGroupRatio).Mul(dDiscount)

	return payMoney.InexactFloat64()
}

func getMinTopup() int64 {
	minTopup := operation_setting.MinTopUp
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		dMinTopup := decimal.NewFromInt(int64(minTopup))
		dQuotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)
		quota, err := common.WalletQuotaFromDecimalStrict(dMinTopup.Mul(dQuotaPerUnit))
		if err != nil {
			return common.MaxWalletQuota
		}
		minTopup = quota
	}
	return int64(minTopup)
}

func getMinTopupForPayment(paymentMethod string) int64 {
	minTopup := getMinTopup()
	switch paymentMethod {
	case "direct-alipay":
		minTopup = int64(setting.AlipayMinTopUp)
	case "direct-wxpay":
		minTopup = int64(setting.WxpayMinTopUp)
	case PaymentMethodPayPal:
		minTopup = int64(setting.PayPalMinTopUp)
	default:
		return minTopup
	}
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		dMinTopup := decimal.NewFromInt(minTopup)
		dQuotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)
		minTopup = dMinTopup.Mul(dQuotaPerUnit).IntPart()
	}
	return minTopup
}

func getTopUpQuota(amount int64) (int, error) {
	quota := decimal.NewFromInt(amount)
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		quotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)
		quota = decimal.NewFromInt(quota.Div(quotaPerUnit).IntPart()).Mul(quotaPerUnit)
	} else {
		quota = quota.Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	}
	return common.WalletQuotaFromDecimalStrict(quota)
}

func getMaxTopUpAmount() int64 {
	if common.QuotaPerUnit <= 0 {
		return 0
	}
	quotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)
	maxStoredAmount := decimal.NewFromInt(common.MaxWalletQuota).
		Div(quotaPerUnit).
		Floor()
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		return maxStoredAmount.Add(decimal.NewFromInt(1)).
			Mul(quotaPerUnit).
			Ceil().
			Sub(decimal.NewFromInt(1)).
			IntPart()
	}
	return maxStoredAmount.IntPart()
}

func validateCreditedQuota(quota decimal.Decimal) (int, error) {
	value, err := common.WalletQuotaFromDecimalStrict(quota)
	if err != nil {
		return 0, common.NewMessage("Top-up quota exceeds the range the system can represent")
	}
	if value <= 0 {
		return 0, common.NewMessage("Top-up quota must be greater than 0")
	}
	return value, nil
}

func validateTopUpQuota(amount int64) (int, error) {
	quota, err := getTopUpQuota(amount)
	if err == nil && quota > 0 {
		return quota, nil
	}
	maxAmount := getMaxTopUpAmount()
	if maxAmount > 0 && amount > maxAmount {
		return 0, common.NewMessage("Top-up amount cannot exceed {{max}}", map[string]any{"max": maxAmount})
	}
	return 0, common.NewMessage("Invalid top-up amount")
}

// paymentError answers payment endpoints in their {"message": "error",
// "data": text} shape. When err is or wraps a *common.Message, the response
// also carries message_key and message_params for the web console.
func paymentError(c *gin.Context, err error) {
	err = common.PublicError(err)
	body := gin.H{"message": "error", "data": err.Error()}
	var message *common.Message
	if errors.As(err, &message) {
		maps.Copy(body, message.Fields())
	}
	c.JSON(http.StatusOK, body)
}

func rejectInvalidCreditedQuota(c *gin.Context, userId int, quota decimal.Decimal) bool {
	creditedQuota, err := validateCreditedQuota(quota)
	if err == nil {
		err = model.ValidateTopUpQuotaCapacity(userId, creditedQuota)
	}
	if err != nil {
		paymentError(c, err)
		return true
	}
	return false
}

func rejectInvalidTopUpQuota(c *gin.Context, userId int, amount int64) bool {
	creditedQuota, err := validateTopUpQuota(amount)
	if err == nil {
		err = model.ValidateTopUpQuotaCapacity(userId, creditedQuota)
	}
	if err != nil {
		paymentError(c, err)
		return true
	}
	return false
}

func RequestEpay(c *gin.Context) {
	var req EpayRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		paymentError(c, common.NewMessage("Invalid parameters"))
		return
	}
	if req.Amount < getMinTopup() {
		paymentError(c, common.NewMessage("Top-up amount cannot be less than {{min}}", map[string]any{"min": getMinTopup()}))
		return
	}
	id := c.GetInt("id")
	if rejectInvalidTopUpQuota(c, id, req.Amount) {
		return
	}

	group, err := model.GetUserGroup(id, true)
	if err != nil {
		paymentError(c, common.NewMessage("Failed to get the user group"))
		return
	}
	payMoney := getPayMoney(req.Amount, group)
	if payMoney < 0.01 {
		paymentError(c, common.NewMessage("Payment amount is too low"))
		return
	}

	if !operation_setting.ContainsPayMethod(req.PaymentMethod) {
		paymentError(c, common.NewMessage("Payment method does not exist"))
		return
	}

	// Only epay-compatible payment methods should reach here
	// PayPal, Stripe, Waffo, Creem have their own dedicated endpoints
	if req.PaymentMethod == "paypal" || req.PaymentMethod == "stripe" || req.PaymentMethod == "waffo" || req.PaymentMethod == "creem" {
		c.JSON(200, gin.H{"message": "error", "data": "该支付方式有专属接口，请调用相应接口"})
		return
	}

	callBackAddress := service.GetCallbackAddress()
	returnUrl, _ := url.Parse(paymentReturnPath("/usage-logs"))
	notifyUrl, _ := url.Parse(callBackAddress + "/api/user/epay/notify")
	tradeNo := fmt.Sprintf("%s%d", common.GetRandomString(6), time.Now().Unix())
	tradeNo = fmt.Sprintf("USR%dNO%s", id, tradeNo)
	client := GetEpayClient()
	if client == nil {
		paymentError(c, common.NewMessage("Payment information has not been configured by administrator"))
		return
	}
	uri, params, err := client.Purchase(&epay.PurchaseArgs{
		Type:           req.PaymentMethod,
		ServiceTradeNo: tradeNo,
		Name:           fmt.Sprintf("TUC%d", req.Amount),
		Money:          strconv.FormatFloat(payMoney, 'f', 2, 64),
		Device:         epay.PC,
		NotifyUrl:      notifyUrl,
		ReturnUrl:      returnUrl,
	})
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Epay failed to start payment user_id=%d trade_no=%s payment_method=%s amount=%d error=%q", id, tradeNo, req.PaymentMethod, req.Amount, err.Error()))
		paymentError(c, common.NewMessage("Failed to start payment"))
		return
	}
	amount := req.Amount
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		dAmount := decimal.NewFromInt(int64(amount))
		dQuotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)
		amount = dAmount.Div(dQuotaPerUnit).IntPart()
	}
	topUp := &model.TopUp{
		UserId:          id,
		Amount:          amount,
		Money:           payMoney,
		TradeNo:         tradeNo,
		PaymentMethod:   req.PaymentMethod,
		PaymentProvider: model.PaymentProviderEpay,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	err = topUp.Insert()
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("Epay failed to create top-up order user_id=%d trade_no=%s payment_method=%s amount=%d error=%q", id, tradeNo, req.PaymentMethod, req.Amount, err.Error()))
		paymentError(c, common.NewMessage("Failed to create order"))
		return
	}
	logger.LogInfo(c.Request.Context(), common.LogText("Epay top-up order created user_id=%d trade_no=%s payment_method=%s amount=%d money=%.2f uri=%q params=%q", id, tradeNo, req.PaymentMethod, req.Amount, payMoney, uri, common.GetJsonString(params)))
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": params, "url": uri})
}

// tradeNo lock
var orderLocks sync.Map
var createLock sync.Mutex

// refCountedMutex 带引用计数的互斥锁，确保最后一个使用者才从 map 中删除
type refCountedMutex struct {
	mu       sync.Mutex
	refCount int
}

// LockOrder 尝试对给定订单号加锁
func LockOrder(tradeNo string) {
	createLock.Lock()
	var rcm *refCountedMutex
	if v, ok := orderLocks.Load(tradeNo); ok {
		rcm = v.(*refCountedMutex)
	} else {
		rcm = &refCountedMutex{}
		orderLocks.Store(tradeNo, rcm)
	}
	rcm.refCount++
	createLock.Unlock()
	rcm.mu.Lock()
}

// UnlockOrder 释放给定订单号的锁
func UnlockOrder(tradeNo string) {
	v, ok := orderLocks.Load(tradeNo)
	if !ok {
		return
	}
	rcm := v.(*refCountedMutex)
	rcm.mu.Unlock()

	createLock.Lock()
	rcm.refCount--
	if rcm.refCount == 0 {
		orderLocks.Delete(tradeNo)
	}
	createLock.Unlock()
}

func EpayNotify(c *gin.Context) {
	if !isEpayWebhookEnabled() {
		logger.LogWarn(c.Request.Context(), common.LogText("Epay webhook rejected reason=webhook_disabled path=%q client_ip=%s", c.Request.RequestURI, c.ClientIP()))
		_, _ = c.Writer.Write([]byte("fail"))
		return
	}

	var params map[string]string

	if c.Request.Method == "POST" {
		// POST 请求：从 POST body 解析参数
		if err := c.Request.ParseForm(); err != nil {
			logger.LogError(c.Request.Context(), common.LogText("Epay webhook failed to parse POST form path=%q client_ip=%s error=%q", c.Request.RequestURI, c.ClientIP(), err.Error()))
			_, _ = c.Writer.Write([]byte("fail"))
			return
		}
		params = lo.Reduce(lo.Keys(c.Request.PostForm), func(r map[string]string, t string, i int) map[string]string {
			r[t] = c.Request.PostForm.Get(t)
			return r
		}, map[string]string{})
	} else {
		// GET 请求：从 URL Query 解析参数
		params = lo.Reduce(lo.Keys(c.Request.URL.Query()), func(r map[string]string, t string, i int) map[string]string {
			r[t] = c.Request.URL.Query().Get(t)
			return r
		}, map[string]string{})
	}
	logger.LogInfo(c.Request.Context(), common.LogText("Epay webhook received request path=%q client_ip=%s method=%s params=%q", c.Request.RequestURI, c.ClientIP(), c.Request.Method, common.GetJsonString(params)))

	if len(params) == 0 {
		logger.LogWarn(c.Request.Context(), common.LogText("Epay webhook params are empty path=%q client_ip=%s", c.Request.RequestURI, c.ClientIP()))
		_, _ = c.Writer.Write([]byte("fail"))
		return
	}
	client := GetEpayClient()
	if client == nil {
		logger.LogError(c.Request.Context(), common.LogText("Epay client is not initialized path=%q client_ip=%s", c.Request.RequestURI, c.ClientIP()))
		_, err := c.Writer.Write([]byte("fail"))
		if err != nil {
			logger.LogError(c.Request.Context(), common.LogText("Epay webhook failed to write response path=%q client_ip=%s error=%q", c.Request.RequestURI, c.ClientIP(), err.Error()))
		}
		return
	}
	verifyInfo, err := client.Verify(params)
	if err != nil || !verifyInfo.VerifyStatus {
		if _, writeErr := c.Writer.Write([]byte("fail")); writeErr != nil {
			logger.LogError(c.Request.Context(), common.LogText("Epay webhook failed to write response path=%q client_ip=%s error=%q", c.Request.RequestURI, c.ClientIP(), writeErr.Error()))
		}
		if err != nil {
			logger.LogWarn(c.Request.Context(), common.LogText("Epay webhook signature verification failed path=%q client_ip=%s verify_error=%q", c.Request.RequestURI, c.ClientIP(), err.Error()))
		} else {
			logger.LogWarn(c.Request.Context(), common.LogText("Epay webhook signature verification failed path=%q client_ip=%s verify_status=false", c.Request.RequestURI, c.ClientIP()))
		}
		return
	}
	if !epayCallbackPartnerMatches(client, params) {
		if _, writeErr := c.Writer.Write([]byte("fail")); writeErr != nil {
			logger.LogError(c.Request.Context(), common.LogText("Epay webhook failed to write response path=%q client_ip=%s error=%q", c.Request.RequestURI, c.ClientIP(), writeErr.Error()))
		}
		logger.LogWarn(c.Request.Context(), common.LogText("Epay webhook partner id mismatch path=%q client_ip=%s callback_pid=%q", c.Request.RequestURI, c.ClientIP(), params["pid"]))
		return
	}
	logger.LogInfo(c.Request.Context(), common.LogText("Epay webhook signature verified trade_no=%s callback_type=%s trade_status=%s client_ip=%s verify_info=%q", verifyInfo.ServiceTradeNo, verifyInfo.Type, verifyInfo.TradeStatus, c.ClientIP(), common.GetJsonString(verifyInfo)))

	if verifyInfo.TradeStatus == epay.StatusTradeSuccess {
		// 进程内锁只是优化；重复/并发回调的正确性由 RechargeEpay 的
		// 数据库行锁 + 事务内状态校验保证（多实例部署下同样安全）。
		LockOrder(verifyInfo.ServiceTradeNo)
		defer UnlockOrder(verifyInfo.ServiceTradeNo)
		alreadyDone, err := model.RechargeEpay(verifyInfo.ServiceTradeNo, verifyInfo.Type, c.ClientIP())
		if err != nil {
			switch {
			case errors.Is(err, model.ErrTopUpNotFound):
				logger.LogWarn(c.Request.Context(), common.LogText("Epay callback order not found trade_no=%s callback_type=%s client_ip=%s verify_info=%q", verifyInfo.ServiceTradeNo, verifyInfo.Type, c.ClientIP(), common.GetJsonString(verifyInfo)))
			case errors.Is(err, model.ErrPaymentMethodMismatch):
				logger.LogWarn(c.Request.Context(), common.LogText("Epay order payment gateway mismatch trade_no=%s callback_type=%s client_ip=%s", verifyInfo.ServiceTradeNo, verifyInfo.Type, c.ClientIP()))
			case errors.Is(err, model.ErrTopUpStatusInvalid):
				logger.LogWarn(c.Request.Context(), common.LogText("Epay order status invalid trade_no=%s callback_type=%s client_ip=%s", verifyInfo.ServiceTradeNo, verifyInfo.Type, c.ClientIP()))
			default:
				logger.LogError(c.Request.Context(), common.LogText("Epay top-up processing failed trade_no=%s client_ip=%s error=%q", verifyInfo.ServiceTradeNo, c.ClientIP(), err.Error()))
			}
			if _, writeErr := c.Writer.Write([]byte("fail")); writeErr != nil {
				logger.LogError(c.Request.Context(), common.LogText("Epay webhook failed to write response trade_no=%s client_ip=%s error=%q", verifyInfo.ServiceTradeNo, c.ClientIP(), writeErr.Error()))
			}
			return
		}
		if alreadyDone {
			logger.LogInfo(c.Request.Context(), common.LogText("Epay duplicate callback ignored trade_no=%s callback_type=%s client_ip=%s", verifyInfo.ServiceTradeNo, verifyInfo.Type, c.ClientIP()))
		} else {
			logger.LogInfo(c.Request.Context(), common.LogText("Epay top-up succeeded trade_no=%s callback_type=%s client_ip=%s", verifyInfo.ServiceTradeNo, verifyInfo.Type, c.ClientIP()))
		}
	} else {
		logger.LogInfo(c.Request.Context(), common.LogText("Epay webhook ignored event trade_no=%s callback_type=%s trade_status=%s client_ip=%s verify_info=%q", verifyInfo.ServiceTradeNo, verifyInfo.Type, verifyInfo.TradeStatus, c.ClientIP(), common.GetJsonString(verifyInfo)))
	}
	if _, writeErr := c.Writer.Write([]byte("success")); writeErr != nil {
		logger.LogError(c.Request.Context(), common.LogText("Epay webhook failed to write response trade_no=%s client_ip=%s error=%q", verifyInfo.ServiceTradeNo, c.ClientIP(), writeErr.Error()))
	}
}

// GetTopUpStatus returns the current state of a top-up order by trade_no.
//
// GET /api/user/topup/status?trade_no=USR...
//
// Ownership: the order's UserId MUST match the JWT-authenticated user id.
// Foreign or non-existent trade numbers return the same 404 "订单不存在"
// response, so a probing user cannot enumerate or confirm other users'
// trade numbers via response-shape differences.
func GetTopUpStatus(c *gin.Context) {
	tradeNo := c.Query("trade_no")
	if tradeNo == "" {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "参数错误"})
		return
	}

	userId := c.GetInt("id")
	topUp := model.GetTopUpByTradeNo(tradeNo)
	if topUp == nil || topUp.UserId != userId {
		// Return the same response for "not found" and "not yours" to avoid
		// leaking the existence of other users' trade numbers.
		c.JSON(http.StatusNotFound, gin.H{"message": "error", "data": "订单不存在"})
		return
	}

	// Active-query fallback: if the order is still pending and stale enough
	// that the async webhook should have arrived, poll the upstream provider
	// once. Reduces user-visible latency when the webhook is slow without
	// hammering the SDK on every poll.
	if topUp.Status == common.TopUpStatusPending && (time.Now().Unix()-topUp.CreateTime) > topUpActiveQueryStaleSeconds {
		if tryActiveQueryTopUp(c.Request.Context(), topUp) {
			// Re-fetch only when the active query completed the order, so the
			// response reflects the new success state. Anomaly state (set on
			// amount mismatch) is intentionally not surfaced; the user keeps
			// seeing "pending" while ops investigates via logs.
			if refreshed := model.GetTopUpByTradeNo(tradeNo); refreshed != nil {
				topUp = refreshed
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"data": gin.H{
			"trade_no":       topUp.TradeNo,
			"status":         topUp.Status,
			"amount":         topUp.Amount,
			"money":          topUp.Money,
			"payment_method": topUp.PaymentMethod,
			"create_time":    topUp.CreateTime,
			"paid_at":        topUp.PaidAt,
			"expire_time":    topUp.ExpireTime,
		},
	})
}

// topUpActiveQueryStaleSeconds is the minimum age (in seconds) a pending
// order must reach before GetTopUpStatus will fall back to an upstream SDK
// query. The threshold exists so frequent polling from the QR-code page does
// not turn into an SDK request storm; the async webhook usually wins within
// a few seconds of the user paying.
const topUpActiveQueryStaleSeconds = 5

// tryActiveQueryTopUp pokes the upstream provider for a single pending order
// and, if the provider confirms the payment, completes the order through
// the same idempotent path as the async notify handlers. Errors are logged
// and swallowed: failure to actively query MUST NOT fail the status read.
//
// Returns true only when the order transitioned to a terminal SUCCESS state
// during this call (so the caller knows to re-fetch). Returns false on any
// non-success outcome including network errors, provider-still-pending, and
// amount mismatches (which set anomaly but stay invisible to the user).
func tryActiveQueryTopUp(ctx context.Context, topUp *model.TopUp) bool {
	switch topUp.PaymentMethod {
	case PaymentMethodAlipay:
		return activeQueryAlipay(ctx, topUp)
	case PaymentMethodWxpay:
		return activeQueryWxpay(ctx, topUp)
	}
	return false
}

func activeQueryAlipay(ctx context.Context, topUp *model.TopUp) bool {
	svc, err := alipayServiceProvider()
	if err != nil || svc == nil {
		log.Printf("topup active query: alipay service unavailable tradeNo=%s err=%v", topUp.TradeNo, err)
		return false
	}
	rsp, err := svc.TradeQuery(ctx, topUp.TradeNo)
	if err != nil || rsp == nil {
		// ACQ.TRADE_NOT_EXIST is expected when the order is still being created
		// on Alipay's side (race between user payment and our active query).
		// The async notify will complete the order later; suppress noisy log.
		if rsp != nil && rsp.SubCode == "ACQ.TRADE_NOT_EXIST" {
			return false
		}
		if err != nil {
			errStr := err.Error()
			if errStr == "ACQ.TRADE_NOT_EXIST" || errStr == "交易不存在" {
				return false
			}
		}
		log.Printf("topup active query: alipay TradeQuery failed tradeNo=%s err=%v", topUp.TradeNo, err)
		return false
	}
	if rsp.TradeStatus != alipay.TradeStatusSuccess && rsp.TradeStatus != alipay.TradeStatusFinished {
		return false
	}
	cents, err := payment.AlipayAmountToCents(rsp.TotalAmount)
	if err != nil {
		reason := fmt.Sprintf("active query: invalid total_amount=%q err=%v", rsp.TotalAmount, err)
		log.Printf("topup active query: %s tradeNo=%s", reason, topUp.TradeNo)
		_ = model.SetTopUpAnomaly(model.DB, topUp.TradeNo, reason)
		return false
	}
	if topUp.PayAmountCents <= 0 {
		// Direct-integration orders ALWAYS set PayAmountCents > 0 at insert
		// (see RequestAlipay). A zero here means data corruption — refuse to
		// finalize so we never grant quota without a verified amount.
		reason := fmt.Sprintf("active query: pay_amount_cents=0 on alipay order tradeNo=%s — refusing", topUp.TradeNo)
		log.Printf("topup active query: %s", reason)
		_ = model.SetTopUpAnomaly(model.DB, topUp.TradeNo, reason)
		return false
	}
	if cents != topUp.PayAmountCents {
		reason := fmt.Sprintf("active query amount mismatch: provider=%d expected=%d", cents, topUp.PayAmountCents)
		log.Printf("topup active query: %s tradeNo=%s", reason, topUp.TradeNo)
		_ = model.SetTopUpAnomaly(model.DB, topUp.TradeNo, reason)
		return false
	}
	paidAt := alipayParseGmt(rsp.SendPayDate)
	_, err = finalizeTopUpSuccess(topUp, rsp.TradeNo, paidAt, "使用支付宝")
	if err != nil {
		log.Printf("topup active query: alipay finalize failed tradeNo=%s err=%v", topUp.TradeNo, err)
	}
	// err==nil means the row is now terminal (either we flipped it this call,
	// or a concurrent caller already did and we observed rows=0).
	return err == nil
}

func activeQueryWxpay(ctx context.Context, topUp *model.TopUp) bool {
	svc, err := wechatPayServiceProvider()
	if err != nil || svc == nil {
		log.Printf("topup active query: wxpay service unavailable tradeNo=%s err=%v", topUp.TradeNo, err)
		return false
	}
	tx, err := svc.QueryOrderByOutTradeNo(ctx, topUp.TradeNo)
	if err != nil || tx == nil {
		// ORDERNOTEXIST is expected when the order is still being created on
		// WeChat's side (race between user payment and our active query). The
		// async notify will complete the order later; suppress noisy log.
		if err != nil {
			errStr := err.Error()
			if errStr == "ORDERNOTEXIST" || errStr == "订单不存在" {
				return false
			}
		}
		log.Printf("topup active query: wxpay QueryOrderByOutTradeNo failed tradeNo=%s err=%v", topUp.TradeNo, err)
		return false
	}
	if tx.TradeState == nil || *tx.TradeState != "SUCCESS" {
		return false
	}
	var providerTxId string
	if tx.TransactionId != nil {
		providerTxId = *tx.TransactionId
	}
	var amountTotal int64
	if tx.Amount != nil && tx.Amount.Total != nil {
		amountTotal = *tx.Amount.Total
	}
	if topUp.PayAmountCents <= 0 {
		reason := fmt.Sprintf("active query: pay_amount_cents=0 on wxpay order tradeNo=%s — refusing", topUp.TradeNo)
		log.Printf("topup active query: %s", reason)
		_ = model.SetTopUpAnomaly(model.DB, topUp.TradeNo, reason)
		return false
	}
	if amountTotal != topUp.PayAmountCents {
		reason := fmt.Sprintf("active query amount mismatch: provider=%d expected=%d", amountTotal, topUp.PayAmountCents)
		log.Printf("topup active query: %s tradeNo=%s", reason, topUp.TradeNo)
		_ = model.SetTopUpAnomaly(model.DB, topUp.TradeNo, reason)
		return false
	}
	var paidAt int64
	if tx.SuccessTime != nil {
		if pt, perr := time.Parse(time.RFC3339, *tx.SuccessTime); perr == nil {
			paidAt = pt.Unix()
		}
	}
	_, err = finalizeTopUpSuccess(topUp, providerTxId, paidAt, "使用微信")
	if err != nil {
		log.Printf("topup active query: wxpay finalize failed tradeNo=%s err=%v", topUp.TradeNo, err)
	}
	return err == nil
}

// finalizeTopUpSuccess is the shared idempotent completion path used by the
// alipay/wxpay async notify handlers and by the active-query fallback in
// GetTopUpStatus. It performs (in one DB transaction):
//  1. CompleteTopUpByCondition (multi-replica safe; only flips pending->success)
//  2. user quota increment (gorm.Expr("quota + ?"))
//
// then, post-commit:
//  3. RecordLog
//
// Atomicity matters: if step 1 committed but step 2 failed (process crash, DB
// error between two independent statements), the order would be permanently
// "success without quota" with no self-healing path. Wrapping both in one
// transaction means either both happen or neither does — a retried webhook
// can then safely complete the order.
//
// providerPrefix is the human-readable Chinese provider name used in the log
// message ("使用支付宝" / "使用微信"), preserving the legacy log format that
// operators may be parsing.
//
// Returns granted=true only when this call actually flipped the order to
// success (the transaction's conditional UPDATE matched 1 row). granted=false
// means a concurrent completion won the race; the caller should treat it as
// a successful idempotent skip. err!=nil means the transaction rolled back
// (state unchanged); the caller should let the upstream provider retry.
//
// The caller MUST hold LockOrder(topUp.TradeNo) when invoking this from a
// path where contention with other notify deliveries is expected; the DB
// conditional update is the authoritative cross-replica boundary.
func finalizeTopUpSuccess(topUp *model.TopUp, providerTxId string, paidAt int64, providerPrefix string) (granted bool, err error) {
	dAmount := decimal.NewFromInt(topUp.Amount)
	dQuotaPerUnit := decimal.NewFromFloat(common.QuotaPerUnit)
	quotaToAdd := dAmount.Mul(dQuotaPerUnit).IntPart()

	granted, err = model.CompleteTopUpAndGrantQuotaAtomic(
		topUp.TradeNo, providerTxId, paidAt, topUp.UserId, quotaToAdd,
	)
	if err != nil {
		return false, err
	}
	if !granted {
		// Already completed by a concurrent caller; idempotent no-op.
		return false, nil
	}
	if quotaToAdd > 0 {
		model.RecordLog(topUp.UserId, model.LogTypeTopup,
			common.NewMessage("{{provider}} online top-up succeeded, amount added: {{quota}}, order: {{order}}",
				map[string]any{"provider": providerPrefix, "quota": logger.LogQuota(int(quotaToAdd)), "order": topUp.TradeNo}))
	}
	return true, nil
}

func RequestAmount(c *gin.Context) {
	var req AmountRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		paymentError(c, common.NewMessage("Invalid parameters"))
		return
	}

	minTopup := getMinTopupForPayment(req.PaymentMethod)
	if req.Amount < minTopup {
		paymentError(c, common.NewMessage("Top-up amount cannot be less than {{min}}", map[string]any{"min": minTopup}))
		return
	}
	id := c.GetInt("id")
	if rejectInvalidTopUpQuota(c, id, req.Amount) {
		return
	}
	group, err := model.GetUserGroup(id, true)
	if err != nil {
		paymentError(c, common.NewMessage("Failed to get the user group"))
		return
	}
	payMoney := getPayMoney(req.Amount, group)
	if payMoney <= 0.01 {
		paymentError(c, common.NewMessage("Payment amount is too low"))
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": strconv.FormatFloat(payMoney, 'f', 2, 64)})
}

func GetUserTopUps(c *gin.Context) {
	userId := c.GetInt("id")
	pageInfo := common.GetPageQuery(c)
	keyword := c.Query("keyword")

	var (
		topups []*model.TopUp
		total  int64
		err    error
	)
	if keyword != "" {
		topups, total, err = model.SearchUserTopUps(userId, keyword, pageInfo)
	} else {
		topups, total, err = model.GetUserTopUps(userId, pageInfo)
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(topups)
	common.ApiSuccess(c, pageInfo)
}

// GetAllTopUps 管理员获取全平台充值记录
func GetAllTopUps(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	keyword := c.Query("keyword")

	var (
		topups []*model.TopUp
		total  int64
		err    error
	)
	if keyword != "" {
		topups, total, err = model.SearchAllTopUps(keyword, pageInfo)
	} else {
		topups, total, err = model.GetAllTopUps(pageInfo)
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(topups)
	common.ApiSuccess(c, pageInfo)
}

type AdminCompleteTopupRequest struct {
	TradeNo string `json:"trade_no"`
}

// AdminCompleteTopUp 管理员补单接口
func AdminCompleteTopUp(c *gin.Context) {
	var req AdminCompleteTopupRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.TradeNo == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}

	// 订单级互斥，防止并发补单
	LockOrder(req.TradeNo)
	defer UnlockOrder(req.TradeNo)

	if err := model.ManualCompleteTopUp(req.TradeNo, c.ClientIP()); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
