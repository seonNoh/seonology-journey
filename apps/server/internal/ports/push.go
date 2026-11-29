package ports

import (
	"context"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

type PushDevice struct {
	ID       domain.ID
	Provider string
	Endpoint string
	P256DH   string
	Auth     string
}

const (
	PushFCM = "fcm"
	PushWeb = "web_push"
)

type PushDeviceRepository interface {
	SaveDevice(context.Context, string, PushDevice) (domain.ID, error)
	DeleteDevice(context.Context, string, domain.ID) error
	GetDevice(context.Context, string, domain.ID) (PushDevice, error)
	ListDevices(context.Context, string) ([]domain.ID, error)
	DeviceOnline(context.Context, domain.ID, time.Time) (bool, error)
	SetPushSession(context.Context, string, domain.ID, string, time.Time) error
	DeletePushSession(context.Context, domain.ID, string) error
}

type PushDelivery interface {
	ValidateDevice(PushDevice) error
	PushDevice(context.Context, PushDevice, PushMessage) error
	VAPIDPublicKey() (string, error)
}
