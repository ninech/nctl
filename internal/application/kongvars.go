package application

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/alecthomas/kong"
	apps "github.com/ninech/apis/apps/v1alpha1"
)

// RequestTimeoutURL redirects to the deplo.io docs entry about the
// request timeout.
const RequestTimeoutURL = "https://docs.nine.ch/a/PZ9dASinFp"

// DefaultReplicas is the number of replicas an application is created with
// when --replicas is not passed.
const DefaultReplicas = 2

// KongVars returns the variables which the flags of the application create and update commands interpolate:
// defaults and help texts they share.
func KongVars() (kong.Vars, error) {
	result := make(kong.Vars)
	result["app_default_size"] = string(apps.DefaultConfig.Size)
	if apps.DefaultConfig.Port == nil {
		return nil, errors.New("no default application port found")
	}
	result["app_default_port"] = strconv.Itoa(int(*apps.DefaultConfig.Port))
	result["app_default_replicas"] = strconv.Itoa(DefaultReplicas)
	if apps.DefaultConfig.EnableBasicAuth == nil {
		return nil, errors.New("no default application basic authentication settings found")
	}
	result["app_default_basic_auth"] = strconv.FormatBool(*apps.DefaultConfig.EnableBasicAuth)

	result["app_default_health_probe_period_seconds"] = "10"

	result["app_default_deploy_job_timeout"] = "5m"
	result["app_default_deploy_job_retries"] = "3"
	result["app_default_scheduled_job_timeout"] = "5m"
	result["app_default_scheduled_job_retries"] = "0"
	result["app_language_help"] = "Language specifies which language your app is. " +
		"If left empty, deploio will detect the language automatically. "
	result["app_build_type_help"] = "Build type of the application. \"dockerfile\" builds it using a " +
		"Dockerfile, \"heroku\" and \"paketo\" build it using the buildpacks of the respective stack."
	result["app_dockerfile_path_help"] = "Specifies the path to the Dockerfile. If left empty a file " +
		"named Dockerfile will be searched in the application code root directory."
	result["allowed_cidrs_help"] = "IPv4 networks in CIDR notation which are allowed to access the public URLs " +
		"of the application, e.g. 203.0.113.0/24. If unset, the application is reachable from everywhere. " +
		"0.0.0.0/0 explicitly allows everything. A change creates a new release."
	result["request_timeout_help"] = fmt.Sprintf("How long a request to the public URLs of the application may go "+
		"without data from the application before it is aborted. Must be between %s and %s. "+
		"If unset, the platform default applies, see %s. A change creates a new release.",
		shortDuration(apps.MinRequestTimeout), shortDuration(apps.MaxRequestTimeout), RequestTimeoutURL)
	result["app_dockerfile_build_context_help"] = "Defines the build context. If left empty, the application code root directory will be used as build context."
	return result, nil
}

// shortDuration formats d like [time.Duration.String] without trailing zero
// units, e.g. "30m" instead of "30m0s".
func shortDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}
