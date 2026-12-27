package cli

import (
	"os"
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

// remotePushers reads the push services that are configured.
func remotePushers() (map[device.Platform]device.Pusher, error) {
	pushers := map[device.Platform]device.Pusher{}
	apple, err := allOrNone(envAPNsKeyFile, envAPNsKeyID, envAPNsTeamID, envAPNsTopic, envAPNsEnvironment)
	if err != nil {
		return nil, err
	}
	if apple != nil {
		key, err := keyfile.Read(apple[0])
		if err != nil {
			return nil, errorx.Wrap(err, string(envAPNsKeyFile), errorx.KindInvalidArgument)
		}
		pusher, err := apns.New(apns.Config{Key: key, KeyID: apple[1], TeamID: apple[2], Topic: apple[3],
			Environment: apple[4]}, nil, time.Now)
		if err != nil {
			return nil, errorx.Wrap(err, "APNs", errorx.KindInvalidArgument)
		}
		pushers[device.PlatformIOS] = pusher
	}
	google, err := allOrNone(envFCMCredentialsFile, envFCMCredentialsType, envFCMProjectID)
	if err != nil {
		return nil, err
	}
	if google != nil {
		credentials, err := keyfile.Read(google[0])
		if err != nil {
			return nil, errorx.Wrap(err, string(envFCMCredentialsFile), errorx.KindInvalidArgument)
		}
		pusher, err := fcm.New(fcm.Config{Credentials: credentials, Type: google[1], ProjectID: google[2]}, nil)
		if err != nil {
			return nil, errorx.Wrap(err, "FCM", errorx.KindInvalidArgument)
		}
		pushers[device.PlatformAndroid] = pusher
	}
	return pushers, nil
}

// allOrNone answers the values of names, nil where none is set.
func allOrNone(names ...envName) ([]string, error) {
	values := make([]string, len(names))
	for i, name := range names {
		values[i] = os.Getenv(string(name))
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
