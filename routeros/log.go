package routeros

import (
	"context"
	"os"
	"strings"

	"github.com/fatih/color"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

type logLevel byte

const (
	TRACE logLevel = 1 + iota
	DEBUG
	INFO
	WARN
	ERROR
)

// ColorizedDebug Used to display provider log color messages.
// Please set the environment variable
func ColorizedDebug(ctx context.Context, msg string, args ...map[string]interface{}) {
	if _, set := os.LookupEnv("ROS_LOG_COLOR"); set {
		color.NoColor = false
	}
	tflog.Debug(ctx, color.GreenString(msg), args...)
}

// debugLogVars are the environment variables that set the level of the log. The provider gets the ones of
// Terraform, and writes its messages whatever they say: Terraform drops the ones below the level.
var debugLogVars = []string{"TF_LOG", "TF_LOG_PROVIDER", "TF_LOG_PROVIDER_ROUTEROS", "TF_ACC_LOG_PATH"}

// debugLogEnabled tells whether anybody can see a debug message. An unknown level is TRACE for Terraform.
func debugLogEnabled() bool {
	for _, name := range debugLogVars {
		switch strings.ToUpper(os.Getenv(name)) {
		case "", "INFO", "WARN", "ERROR", "OFF":
		default:
			return true
		}
	}
	return false
}

// debugBody logs a request or a reply. body returns it with the secrets hidden, which takes long for a large
// one, so it is not called when nobody can see the message.
func debugBody(ctx context.Context, prefix string, body func() string) {
	if debugLogEnabled() {
		ColorizedDebug(ctx, prefix+body())
	}
}

func ColorizedMessage(ctx context.Context, level logLevel, msg string, args ...map[string]interface{}) {
	if _, set := os.LookupEnv("ROS_LOG_COLOR"); set {
		color.NoColor = false
	}
	switch level {
	case TRACE:
		tflog.Trace(ctx, color.GreenString(msg), args...)
	case DEBUG:
		tflog.Debug(ctx, color.GreenString(msg), args...)
	case INFO:
		tflog.Info(ctx, color.HiBlueString(msg), args...)
	case WARN:
		tflog.Warn(ctx, color.HiRedString(msg), args...)
	case ERROR:
		tflog.Error(ctx, color.HiRedString(msg), args...)
	}
}
