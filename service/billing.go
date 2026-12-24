package service

import (
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
)

const (
	BillingSourceWallet       = "wallet"
	BillingSourceSubscription = "subscription"
)

// PreConsumeBilling 根据用户计费偏好创建 BillingSession 并执行预扣费。
// 会话存储在 relayInfo.Billing 上，供后续 Settle / Refund 使用。
// 会话已存在时（任务重试换到另一个渠道）把预扣补到 preConsumedQuota，
// 和首次预扣一样必须由余额覆盖。
//
// 这是预扣费的唯一入口，所以「余额不足导致扣费失败」的提醒也挂在它的出口上：
// 每个出口都由 defer 检查一次，只在请求最终被拒时提醒，中间失败（例如
// wallet_first 回退订阅后成功）不会误报。
func PreConsumeBilling(c *gin.Context, preConsumedQuota int, relayInfo *relaycommon.RelayInfo) (apiErr *types.NewAPIError) {
	defer func() {
		notifyEmptyWalletRejection(apiErr, relayInfo)
	}()

	if relayInfo != nil && relayInfo.QuotaClamp != nil {
		return types.NewErrorWithStatusCode(
			relayInfo.QuotaClamp,
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if preConsumedQuota < 0 {
		return types.NewErrorWithStatusCode(
			fmt.Errorf("pre-consume quota cannot be negative: %d", preConsumedQuota),
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if relayInfo != nil && relayInfo.Billing != nil {
		if err := relayInfo.Billing.ReserveBeforeSubmit(preConsumedQuota); err != nil {
			var apiErr *types.NewAPIError
			if errors.As(err, &apiErr) {
				return apiErr
			}
			return types.NewErrorWithStatusCode(err, types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry())
		}
		return nil
	}
	session, apiErr := NewBillingSession(c, relayInfo, preConsumedQuota)
	if apiErr != nil {
		return apiErr
	}
	relayInfo.Billing = session
	return nil
}

// emptyWalletNoticeBackoff is the minimum gap between two empty-balance
// notices for one user. The send itself is limited by CheckNotificationLimit,
// but a user whose key has stopped working can still fire thousands of
// rejected requests inside one limit window; the backoff keeps that from
// paying for a quota read per request.
const emptyWalletNoticeBackoff = time.Minute

// emptyWalletNoticeLast holds the last notice time per user, guarded by
// emptyWalletNoticeMu. The map is pruned once it grows large so it stays bounded
// by the users rejected recently rather than every user ever rejected.
var (
	emptyWalletNoticeMu   sync.Mutex
	emptyWalletNoticeLast = map[int]time.Time{}
)

// Pruning runs only when the map exceeds emptyWalletNoticePruneSize entries and
// drops entries whose backoff expired at least emptyWalletNoticePruneAge ago.
const (
	emptyWalletNoticePruneSize = 1024
	emptyWalletNoticePruneAge  = 10 * time.Minute
)

// notifyEmptyWalletRejection reminds a user whose balance is 0 that their request was
// rejected for lack of balance. A rejected request is the one case the low-quota
// reminder in quota.go cannot cover: that one fires after a charge has already
// succeeded, so a user with no balance to charge never hears from it.
//
// It follows the site's reminder setting but not the user's: the site switch decides
// whether this site sends balance notices at all, while the user's switch only asks for
// at most one notice when a balance crosses a threshold. A user who chose the message
// center receives it there. Its own notification type gives it its own limit budget, so
// a low-balance reminder cannot use up the one that reaches the user whose key has
// stopped working. It runs in the background and never affects the billing result or
// the error the client receives.
func notifyEmptyWalletRejection(apiErr *types.NewAPIError, relayInfo *relaycommon.RelayInfo) {
	if !common.QuotaRemindEnabled {
		return
	}
	if apiErr == nil || relayInfo == nil || relayInfo.IsPlayground || relayInfo.UserId == 0 {
		return
	}
	if apiErr.GetErrorCode() != types.ErrorCodeInsufficientUserQuota {
		return
	}
	now := time.Now()
	emptyWalletNoticeMu.Lock()
	if last, ok := emptyWalletNoticeLast[relayInfo.UserId]; ok && now.Sub(last) < emptyWalletNoticeBackoff {
		emptyWalletNoticeMu.Unlock()
		return
	}
	emptyWalletNoticeLast[relayInfo.UserId] = now
	if len(emptyWalletNoticeLast) > emptyWalletNoticePruneSize {
		for id, at := range emptyWalletNoticeLast {
			if now.Sub(at) >= emptyWalletNoticePruneAge {
				delete(emptyWalletNoticeLast, id)
			}
		}
	}
	emptyWalletNoticeMu.Unlock()

	gopool.Go(func() {
		balance, err := model.GetUserQuota(relayInfo.UserId, false)
		if err != nil {
			common.SysError(common.LogText("failed to read the quota of user %d for the empty-balance notice: %s", relayInfo.UserId, err.Error()))
			return
		}
		if balance > 0 {
			return
		}

		lang := relayInfo.UserSetting.Language
		notifyType := deliveryMethod(relayInfo.UserSetting)
		title := notifyTitle(lang, notifyType, i18n.MsgNotifyQuotaEmptyTitle, i18n.MsgCampusItemQuotaEmpty)
		content, values := quotaEmptyNotifyContent(lang, notifyType, relayInfo.OriginModelName, PaymentReturnURL("/wallet"))
		if err := NotifyUser(relayInfo.UserId, relayInfo.UserEmail, relayInfo.UserSetting, dto.NewNotify(dto.NotifyTypeQuotaEmpty, title, content, values)); err != nil {
			common.SysError(common.LogText("failed to send the empty-balance notice to user %d: %s", relayInfo.UserId, err.Error()))
		}
	})
}

// ---------------------------------------------------------------------------
// SettleBilling — 后结算辅助函数
// ---------------------------------------------------------------------------

func settlementToken(info *relaycommon.RelayInfo) *model.SettlementToken {
	// Legacy wallet-only calls can have neither a session nor a token.
	if info.IsPlayground || (info.Billing == nil && info.TokenId == 0 && info.TokenKey == "") {
		return nil
	}
	return &model.SettlementToken{ID: info.TokenId, Key: info.TokenKey}
}

// isEmptyGenerationFailure 只识别生成失败且没有实际产出的请求。
// 禁止仅凭输出 Token 为 0 免扣费。Embedding、重排、审核等接口本来就可能只计输入，
// Gemini 的生成和向量接口还共用同一个 RelayMode，必须按原始请求类型区分。
func isEmptyGenerationFailure(info *relaycommon.RelayInfo, usage *dto.Usage) bool {
	if info.Generation.HasOutput || info.Generation.DownstreamStopped || info.PerformanceBusinessRejection {
		return false
	}
	switch info.RelayFormat {
	case types.RelayFormatOpenAI:
		if info.RelayMode != relayconstant.RelayModeChatCompletions && info.RelayMode != relayconstant.RelayModeCompletions {
			return false
		}
	case types.RelayFormatClaude, types.RelayFormatOpenAIResponses:
		// Messages and Responses are generation protocols.
	case types.RelayFormatGemini:
		if _, ok := info.Request.(*dto.GeminiChatRequest); !ok || info.RelayMode != relayconstant.RelayModeGemini {
			return false
		}
	default:
		return false
	}
	failed := info.Generation.JSONUnfinished
	if info.StreamStatus != nil {
		failed = info.StreamStatus.FailedOrInterrupted()
	}
	return failed && !hasBillableOutput(info, usage)
}

// settleUsageQuota 在定价后、扣款和更新用量前统一判断「无输出失败不扣费」。
// 协议层只记录响应事实，不能为免扣费改写响应或触发重试。命中后仍须以 0 结算，
// 提前返回会留下预扣额度。消费日志必须使用本函数返回的实际扣费金额。
//
// 结算回滚时只扣了预扣额。提交结果未知时保留预扣额和预期扣费金额，供管理员核对。
func settleUsageQuota(ctx *gin.Context, info *relaycommon.RelayInfo, usage *dto.Usage, quota int, billable bool) (int, map[string]any) {
	info.EmptyFailure = isEmptyGenerationFailure(info, usage)
	if info.EmptyFailure && info.HasChannelMeta() && info.ChannelSetting.NoChargeEmptyFailure {
		quota, billable = 0, false
	}
	var admin map[string]any
	if err := SettleBilling(ctx, info, quota); err != nil {
		logger.LogError(ctx, common.LogText("error settling billing: %s", err.Error()))
		reserved := info.FinalPreConsumedQuota
		if info.Billing != nil {
			reserved = info.Billing.GetPreConsumedQuota()
		}
		unknown := errors.Is(err, model.ErrSettlementCommitUnknown)
		admin = map[string]any{
			"settlement_failure": map[string]any{
				"expected_quota": quota, "pre_consumed_quota": reserved, "commit_unknown": unknown,
			},
		}
		if !unknown {
			quota = reserved
		}
	}
	if billable || quota > 0 {
		model.UpdateUserUsedQuotaAndRequestCount(info.UserId, quota)
		model.UpdateChannelUsedQuota(info.ChannelId, quota)
	}
	return quota, admin
}

// SettleBilling 执行调用方确定的最终扣款。不要在这里重新判断免扣费，
// 否则扣款会和 settleUsageQuota 记录的用量、消费日志不一致。
// 如果 RelayInfo 上有 BillingSession 则通过 session 结算，
// 否则回退到旧的 PostConsumeQuota 路径（兼容按次计费等场景）。
func SettleBilling(ctx *gin.Context, relayInfo *relaycommon.RelayInfo, actualQuota int) error {
	if relayInfo.RealtimeCommitUnknown {
		return model.ErrSettlementCommitUnknown
	}
	if actualQuota < 0 {
		return errors.New("actual quota cannot be negative")
	}
	if relayInfo.Billing != nil {
		preConsumed := relayInfo.Billing.GetPreConsumedQuota()
		delta := actualQuota - preConsumed

		if delta > 0 {
			logger.LogInfo(ctx, common.LogText("charging the difference after pre-consume: %s (actual %s, pre-consumed %s)",
				logger.FormatQuota(delta),
				logger.FormatQuota(actualQuota),
				logger.FormatQuota(preConsumed),
			))
		} else if delta < 0 {
			logger.LogInfo(ctx, common.LogText("refunding the difference after pre-consume: %s (actual %s, pre-consumed %s)",
				logger.FormatQuota(-delta),
				logger.FormatQuota(actualQuota),
				logger.FormatQuota(preConsumed),
			))
		} else {
			logger.LogInfo(ctx, common.LogText("pre-consumed quota matches the actual quota, no adjustment: %s (per-request billing)",
				logger.FormatQuota(actualQuota),
			))
		}

		if err := relayInfo.Billing.Settle(actualQuota); err != nil {
			return err
		}

		// 发送额度通知（订阅计费使用订阅剩余额度）
		if actualQuota != 0 {
			if relayInfo.BillingSource == BillingSourceSubscription {
				checkAndSendSubscriptionQuotaNotify(relayInfo)
			} else {
				checkAndSendQuotaNotify(relayInfo)
			}
		}
		return nil
	}

	// 回退：无 BillingSession 时使用旧路径
	quotaDelta := actualQuota - relayInfo.FinalPreConsumedQuota
	if quotaDelta != 0 {
		return PostConsumeQuota(relayInfo, quotaDelta, relayInfo.FinalPreConsumedQuota, true)
	}
	return nil
}
