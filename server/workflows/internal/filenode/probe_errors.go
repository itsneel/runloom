package filenode

import (
	"context"
	"errors"
	"net"

	"github.com/aws/smithy-go"
)

var errAWSCredentials = errors.New("the Workflows API could not obtain AWS credentials")

var errIdentityGrant = errors.New(
	"no workload identity grant for this team, storage location and access level",
)

// ProbeError exposes diagnostic categories, without returning SDK messages, URLs or credentials.
func ProbeError(err error, provider string) error {
	if errors.Is(err, errIdentityGrant) {
		return errIdentityGrant
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("the Workflows API timed out while testing storage")
	}
	if provider == "s3" {
		if errors.Is(err, errAWSCredentials) {
			return errAWSCredentials
		}
		var api smithy.APIError
		if errors.As(err, &api) {
			switch api.ErrorCode() {
			case "AccessDenied", "AllAccessDisabled":
				return errors.New(
					"AWS denied access. Check the Workflows API role and s3:ListBucket for " +
						"the selected base path",
				)
			case "NoSuchBucket", "PermanentRedirect", "AuthorizationHeaderMalformed":
				return errors.New("check the S3 bucket name and region")
			case "InvalidAccessKeyId", "ExpiredToken", "InvalidToken", "SignatureDoesNotMatch":
				return errors.New("AWS rejected the Workflows API storage credentials")
			}
		}
	}
	var network net.Error
	if errors.As(err, &network) {
		return errors.New("the Workflows API could not reach the storage provider")
	}
	return errors.New(
		"could not list the storage base path; check the location, connectivity and " +
			"list permissions",
	)
}
