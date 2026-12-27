package cli

import (
	"slices"
	"time"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam-server/platform/internal/device/apns"
	"github.com/garamsh/garam-server/platform/internal/device/fcm"
	"github.com/garamsh/garam-server/platform/internal/keyfile"
	"github.com/garamsh/garam/lib/errorx"
)

// What each push service is sent with (ADR-0450). Of one service all are
// set or none, and none leaves that kind of phone unwoken.
const (
	envAPNsKeyFile     envName = "GARAM_REMOTE_PUSH_APNS_KEY_FILE"
	envAPNsKeyID       envName = "GARAM_REMOTE_PUSH_APNS_KEY_ID"
	envAPNsTeamID      envName = "GARAM_REMOTE_PUSH_APNS_TEAM_ID"
	envAPNsTopic       envName = "GARAM_REMOTE_PUSH_APNS_TOPIC"
	envAPNsEnvironment envName = "GARAM_REMOTE_PUSH_APNS_ENVIRONMENT"

	envFCMCredentialsFile envName = "GARAM_REMOTE_PUSH_FCM_CREDENTIALS_FILE"
	envFCMCredentialsType envName = "GARAM_REMOTE_PUSH_FCM_CREDENTIALS_TYPE"
	envFCMProjectID       envName = "GARAM_REMOTE_PUSH_FCM_PROJECT_ID"
)

// remotePushers reads the push services that are configured. One whose
// configuration does not hold is told to report and left off, so that it
// stops neither the other nor the server.
func remotePushers(report func(error)) map[device.Platform]device.Pusher {
	pushers := map[device.Platform]device.Pusher{}
	for platform, read := range map[device.Platform]func() (device.Pusher, error){
		device.PlatformIOS: applePusher, device.PlatformAndroid: googlePusher,
	} {
		pusher, err := read()
		if err != nil {
			report(err)
			continue
		}
		if pusher != nil {
			pushers[platform] = pusher
		}
	}
	return pushers
}

// applePusher answers nil where APNs is not configured.
func applePusher() (device.Pusher, error) {
	apple, err := allOrNone(envAPNsKeyFile, envAPNsKeyID, envAPNsTeamID, envAPNsTopic, envAPNsEnvironment)
	if err != nil || apple == nil {
		return nil, err
	}
	key, err := keyfile.Read(apple[0])
	if err != nil {
		return nil, errorx.Wrap(err, string(envAPNsKeyFile), errorx.KindInvalidArgument)
	}
	pusher, err := apns.New(apns.Config{Key: key, KeyID: apple[1], TeamID: apple[2], Topic: apple[3],
		Environment: apple[4]}, nil, time.Now)
	if err != nil {
		return nil, errorx.Wrap(err, "APNs", errorx.KindInvalidArgument)
	}
	return pusher, nil
}

// googlePusher answers nil where FCM is not configured.
func googlePusher() (device.Pusher, error) {
	google, err := allOrNone(envFCMCredentialsFile, envFCMCredentialsType, envFCMProjectID)
	if err != nil || google == nil {
		return nil, err
	}
	credentials, err := keyfile.Read(google[0])
	if err != nil {
		return nil, errorx.Wrap(err, string(envFCMCredentialsFile), errorx.KindInvalidArgument)
	}
	pusher, err := fcm.New(fcm.Config{Credentials: credentials, Type: google[1], ProjectID: google[2]}, nil)
	if err != nil {
		return nil, errorx.Wrap(err, "FCM", errorx.KindInvalidArgument)
	}
	return pusher, nil
}

// allOrNone answers the values of names, nil where none is set.
func allOrNone(names ...envName) ([]string, error) {
	values := make([]string, len(names))
	for i, name := range names {
		values[i] = envOr(name, "")
	}
	if !slices.ContainsFunc(values, func(v string) bool { return v != "" }) {
		return nil, nil
	}
	for i, value := range values {
		if value == "" {
			return nil, errorx.New(errorx.KindInvalidArgument,
				string(names[i])+" is needed once any of its push service is set")
		}
	}
	return values, nil
}
