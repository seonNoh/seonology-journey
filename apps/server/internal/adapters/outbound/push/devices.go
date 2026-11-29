package push

import (
	"context"
	"crypto/ecdh"
	"net/url"
	"regexp"
	"slices"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

type Devices struct {
	FCM            *FCMAdapter
	Web            *WebPushAdapter
	AllowedOrigins []string
}

var fcmToken = regexp.MustCompile(`^[A-Za-z0-9_:\-]+$`)

func (a Devices) ValidateDevice(device ports.PushDevice) error {
	switch device.Provider {
	case ports.PushFCM:
		if len(device.Endpoint) <= 4096 && fcmToken.MatchString(device.Endpoint) && device.P256DH == "" && device.Auth == "" {
			return nil
		}
	case ports.PushWeb:
		target := WebPushSubscription{Endpoint: device.Endpoint, P256DH: device.P256DH, Auth: device.Auth}
		if len(target.Endpoint) <= 4096 && len(target.P256DH) <= 100 && len(target.Auth) <= 32 {
			return validateSubscription(target, func(host string) bool {
				return slices.ContainsFunc(a.AllowedOrigins, func(value string) bool {
					u, err := url.Parse(value)
					return err == nil && u.Scheme == "https" && origin(u) == host
				})
			})
		}
	}
	return domain.ErrValidation
}

func validateSubscription(target WebPushSubscription, allowed func(string) bool) error {
	u, err := url.Parse(target.Endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || !allowed(origin(u)) {
		return domain.ErrValidation
	}
	p256, err := decodeKey(target.P256DH)
	if err != nil {
		return domain.ErrValidation
	}
	if _, err := ecdh.P256().NewPublicKey(p256); err != nil {
		return domain.ErrValidation
	}
	auth, err := decodeKey(target.Auth)
	if err != nil || len(auth) != 16 {
		return domain.ErrValidation
	}
	return nil
}

func (a Devices) VAPIDPublicKey() (string, error) {
	if a.Web == nil {
		return "", domain.ErrProviderUnavailable
	}
	return a.Web.PublicKey(), nil
}

func (a Devices) PushDevice(ctx context.Context, d ports.PushDevice, message ports.PushMessage) error {
	switch {
	case d.Provider == ports.PushFCM && a.FCM != nil:
		_, err := a.FCM.SendToToken(ctx, d.Endpoint, message)
		return err
	case d.Provider == ports.PushWeb && a.Web != nil:
		return a.Web.SendToSubscription(ctx, WebPushSubscription{Endpoint: d.Endpoint, P256DH: d.P256DH, Auth: d.Auth}, message)
	default:
		return domain.ErrProviderUnavailable
	}
}
