package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/msgcenter"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

// messageChannels picks the channels one notice goes out through: what the site sends
// through, narrowed to the user's own choice when they made one, minus any channel whose
// required field the site has not configured (EIP also needs a message source). A
// channel the centre cannot fill in fails the whole message, taking down the channels
// that would have worked, so an unusable one is dropped instead.
func messageChannels(settings *system_setting.MessageCenterSettings, chosen string, userId int) ([]string, string) {
	channels := settings.EffectiveChannels()
	if chosen = strings.TrimSpace(chosen); chosen != "" {
		// One split; the DeleteFunc below only looks the channel up.
		allowed := make(map[string]struct{})
		for channel := range strings.SplitSeq(chosen, ",") {
			if channel = strings.TrimSpace(channel); channel != "" {
				allowed[channel] = struct{}{}
			}
		}
		channels = slices.DeleteFunc(channels, func(channel string) bool {
			_, ok := allowed[channel]
			return !ok
		})
	}

	moduleID := settings.EffectiveModuleID()
	if slices.Contains(channels, msgcenter.ChannelEIP) && moduleID == "" {
		common.SysLog(common.LogText("the message center EIP channel is selected for user %d but no message source is configured, sending without it", userId))
		channels = slices.DeleteFunc(channels, func(channel string) bool {
			return channel == msgcenter.ChannelEIP
		})
	}
	return channels, moduleID
}

// sendCampusNotify delivers a notice through the campus message center, addressed to the
// recipient's campus account (their CAS unified account, the 学工号 the center files
// messages under).
//
// A site that has not configured the center, or a recipient who has no campus account
// linked, is not an error: the notice is simply not deliverable, and the caller's other
// work must not depend on it.
func sendCampusNotify(userId int, userSetting dto.UserSetting, data dto.Notify) error {
	settings := system_setting.GetMessageCenterSettings()
	if !settings.IsConfigured() {
		common.SysLog(common.LogText("message center is not configured, skip sending campus notify to user %d", userId))
		return nil
	}

	user, err := model.GetUserById(userId, false)
	if err != nil {
		return fmt.Errorf("failed to load user %d for campus notify: %w", userId, err)
	}
	if strings.TrimSpace(user.CasId) == "" {
		common.SysLog(common.LogText("user %d has no campus account, skip sending campus notify", userId))
		return nil
	}

	channels, moduleID := messageChannels(settings, userSetting.CampusChannels, userId)
	if len(channels) == 0 {
		common.SysLog(common.LogText("no channel is left to reach user %d, skip sending campus notify", userId))
		return nil
	}

	detail := data.Content
	for _, value := range data.Values {
		detail = strings.Replace(detail, dto.ContentValueParam, fmt.Sprintf("%v", value), 1)
	}
	// A campus message lands in a shared portal or app next to messages from other
	// systems, which all arrive as a to-do item. The notice is rendered the same way:
	// the title names the sender, the site and the item, and the body repeats that line
	// before the detail. The item is the notice's own title (for a quota notice, the
	// balance that ran low), so the site name takes part in the item label.
	label := data.Title
	if siteName := strings.TrimSpace(common.SystemName); siteName != "" {
		label = siteName + "-" + label
	}
	params := map[string]any{
		"Sender": i18n.Translate(userSetting.Language, i18n.MsgCampusSender),
		"Label":  label,
		"Detail": detail,
	}
	title := i18n.Translate(userSetting.Language, i18n.MsgCampusTodoTitle, params)
	content := i18n.Translate(userSetting.Language, i18n.MsgCampusTodoContent, params)

	topUpURL := PaymentReturnURL("/wallet")
	message := &msgcenter.Message{
		Title:       title,
		Content:     content,
		Channels:    strings.Join(channels, ","),
		IntReceiver: user.CasId,
		BtnText:     strings.TrimSpace(settings.ButtonText),
		PCURL:       topUpURL,
		MobileURL:   topUpURL,
		Template:    settings.EffectiveTemplate(),
	}
	// Each channel carries its own required field: the centre rejects the message when
	// one is missing, so it is filled in from the channel list the message sends to.
	for _, channel := range channels {
		switch channel {
		case msgcenter.ChannelWeChat:
			message.WeChatMsgType = settings.EffectiveWeChatMsgType()
		case msgcenter.ChannelDingTalk:
			message.DingMsgType = msgcenter.DingTalkMsgTypeText
		case msgcenter.ChannelEIP:
			message.ModuleID = moduleID
		}
	}

	baseURL := settings.EffectiveBaseURL()
	if strings.HasPrefix(baseURL, "http://") {
		common.SysLog(common.LogText("the message center is configured over plain HTTP; the appId and token travel unencrypted, use https when the centre supports it"))
	}
	client := msgcenter.NewClient(baseURL, settings.AppID, settings.Token)
	// The send happens inline on whatever path asked for the notice, so its
	// wait is bounded here regardless of how the caller was invoked.
	ctx, cancel := context.WithTimeout(context.Background(), msgcenter.DefaultTimeout)
	defer cancel()
	msgId, err := client.SendMsg(ctx, message)
	if err != nil {
		var apiErr *msgcenter.APIError
		if errors.As(err, &apiErr) {
			return fmt.Errorf("message center rejected the campus notify for user %d: code %d: %s", userId, apiErr.Code, apiErr.Message)
		}
		return err
	}

	common.SysLog(common.LogText("campus notify sent to user %d: %s", userId, msgId))
	return nil
}
