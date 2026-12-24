package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

func writeJSONError(w io.Writer, cfg settings, err error, fallbackCode string) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(commandErrorResult{
		Operation:     operationFromSettings(cfg),
		DryRun:        cfg.DryRun,
		ConfigFile:    cfg.ConfigPath,
		ResourceCount: len(cfg.Buckets),
		Error: commandErrorDetail{
			Code:    errorCode(err, fallbackCode),
			Message: renderErrorMessage(err),
			Detail:  renderErrorDetail(err),
		},
	})
}

func renderErrorMessage(err error) string {
	var notFound bucketNotFoundError
	if errors.As(err, &notFound) {
		return notFound.Error()
	}
	return err.Error()
}

func renderErrorDetail(err error) string {
	var notFound bucketNotFoundError
	if errors.As(err, &notFound) && notFound.Cause != nil {
		return notFound.Cause.Error()
	}
	return ""
}

func errorCode(err error, fallback string) string {
	var notFound bucketNotFoundError
	if errors.As(err, &notFound) {
		return "not_found"
	}
	var exists bucketExistsError
	if errors.As(err, &exists) {
		return "already_exists"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if fallback != "" {
		return fallback
	}
	return "error"
}

func renderText(result provisionResult) string {
	title := "S3 Provisioning Result"
	switch result.Operation {
	case operationDelete:
		title = "S3 Delete Result"
	case operationRepair:
		title = "S3 Policy Repair Result"
	case operationRetention:
		title = "S3 Default Retention Result"
	}
	lines := []string{
		title,
		strings.Repeat("=", len(title)),
		fmt.Sprintf("Resources: %d", result.ResourceCount),
	}

	if result.ConfigFile != "" {
		lines = append(lines, fmt.Sprintf("Config file: %s", result.ConfigFile))
	}
	if result.DryRun {
		lines = append(lines, "Mode: dry-run")
	}

	if result.Changed != nil {
		return strings.Join(append(lines, renderSharedUserText(result)...), "\n")
	}

	for _, resource := range result.Resources {
		if result.Operation == operationRepair {
			policyRepairLabel := "Scoped access policy repaired"
			if result.DryRun {
				policyRepairLabel = "Scoped access policy repair planned"
			}
			lines = append(lines,
				"",
				fmt.Sprintf("Bucket: %s", resource.BucketName),
				fmt.Sprintf("Endpoint: %s", emptyFallback(resource.Endpoint, "(default AWS SDK resolution)")),
				fmt.Sprintf("Region: %s", resource.Region),
				fmt.Sprintf("%s: %s", policyRepairLabel, yesNo(resource.AccessPolicyApplied)),
			)
			for _, warning := range resource.Warnings {
				lines = append(lines, fmt.Sprintf("Warning: %s", warning))
			}
			continue
		}

		if result.Operation == operationDelete {
			bucketDeleteLabel := "Bucket deleted"
			if result.DryRun {
				bucketDeleteLabel = "Bucket delete planned"
			}
			lines = append(lines,
				"",
				fmt.Sprintf("Bucket: %s", resource.BucketName),
				fmt.Sprintf("Endpoint: %s", emptyFallback(resource.Endpoint, "(default AWS SDK resolution)")),
				fmt.Sprintf("Region: %s", resource.Region),
				fmt.Sprintf("%s: %s", bucketDeleteLabel, yesNo(resource.Deleted)),
			)
			if resource.OwnerUserID != "" {
				lines = append(lines,
					fmt.Sprintf("Versioning enabled: %s", yesNo(resource.VersioningEnabled)),
					fmt.Sprintf("Encryption enabled: %s", yesNo(resource.EncryptionEnabled)),
					fmt.Sprintf("Owner user ID: %s", resource.OwnerUserID),
				)
			}
			if resource.ObjectsToDelete != nil {
				lines = append(lines, fmt.Sprintf("Object versions to delete: %d, not counting delete markers", *resource.ObjectsToDelete))
			}
			if resource.CredentialsToDelete != nil {
				lines = append(lines, fmt.Sprintf("Access keys to delete: %d", *resource.CredentialsToDelete))
			}
			if !result.DryRun {
				lines = append(lines, fmt.Sprintf("Objects deleted: %d", resource.ObjectsDeleted))
				if resource.CredentialsDeleted > 0 {
					lines = append(lines, fmt.Sprintf("Credentials deleted: %d", resource.CredentialsDeleted))
				}
			}
			for _, warning := range resource.Warnings {
				lines = append(lines, fmt.Sprintf("Warning: %s", warning))
			}
			continue
		}

		bucketCreateLabel := "Bucket created"
		versioningLabel := "Versioning enabled"
		encryptionLabel := "Encryption enabled"
		bucketPolicyLabel := "Bucket policy applied"
		scopedCredentialLabel := "Scoped credentials created"
		if result.DryRun {
			bucketCreateLabel = "Bucket create planned"
			versioningLabel = "Versioning requested"
			encryptionLabel = "Encryption requested"
			bucketPolicyLabel = "Bucket policy planned"
			scopedCredentialLabel = "Scoped credentials planned"
		}

		lines = append(lines,
			"",
			fmt.Sprintf("Bucket: %s", resource.BucketName),
			fmt.Sprintf("Endpoint: %s", emptyFallback(resource.Endpoint, "(default AWS SDK resolution)")),
			fmt.Sprintf("Region: %s", resource.Region),
			fmt.Sprintf("%s: %s", bucketCreateLabel, yesNo(resource.Created)),
			fmt.Sprintf("%s: %s", versioningLabel, yesNo(resource.VersioningEnabled)),
			fmt.Sprintf("%s: %s", encryptionLabel, yesNo(resource.EncryptionEnabled)),
			fmt.Sprintf("%s: %s", bucketPolicyLabel, yesNo(resource.BucketPolicyApplied)),
		)
		if resource.ObjectLockEnabled {
			lines = append(lines, "Object Lock: on, with no default retention")
		}

		if resource.BucketPolicySource != "" {
			lines = append(lines, fmt.Sprintf("Bucket policy source: %s", resource.BucketPolicySource))
		}

		if resource.ScopedCredentials != nil {
			identityLabel := "IAM user"
			policyLabel := "Credential policy template"
			if resource.ScopedCredentials.Provider == providerOVH {
				identityLabel = "OVH user"
				policyLabel = "OVH storage policy role"
			}

			lines = append(lines,
				fmt.Sprintf("%s: %s", scopedCredentialLabel, yesNo(true)),
				fmt.Sprintf("%s: %s", identityLabel, resource.ScopedCredentials.UserName),
				fmt.Sprintf("%s: %s", policyLabel, resource.ScopedCredentials.PolicyTemplate),
				fmt.Sprintf("Access key ID: %s", resource.ScopedCredentials.AccessKeyID),
				fmt.Sprintf("Secret access key: %s", resource.ScopedCredentials.SecretAccessKey),
			)
			if resource.ScopedCredentials.UserID != "" {
				lines = append(lines, fmt.Sprintf("User ID: %s", resource.ScopedCredentials.UserID))
			}
		}

		for _, change := range resource.Changes {
			lines = append(lines, fmt.Sprintf("Change made: %s", change))
		}

		if resource.CredentialsRotated {
			rotationLabel := "Credentials rotated"
			if result.DryRun {
				rotationLabel = "Credential rotation planned"
			}
			lines = append(lines, fmt.Sprintf("%s: yes", rotationLabel))
			if !result.DryRun {
				lines = append(lines, fmt.Sprintf("Previous credentials deleted: %d", resource.CredentialsDeleted))
			}
		}
		for _, warning := range resource.Warnings {
			lines = append(lines, fmt.Sprintf("Warning: %s", warning))
		}
	}

	return strings.Join(lines, "\n")
}

func renderSharedUserText(result provisionResult) []string {
	changeLabel := "Change made"
	noChanges := "Changes made: none"
	if result.DryRun {
		changeLabel = "Change planned"
		noChanges = "Changes planned: none"
	}
	renderChanges := func(lines, changes []string) []string {
		if len(changes) == 0 {
			return append(lines, noChanges)
		}
		for _, change := range changes {
			lines = append(lines, fmt.Sprintf("%s: %s", changeLabel, change))
		}
		return lines
	}

	lines := make([]string, 0)
	for _, resource := range result.Resources {
		lines = append(lines,
			"",
			fmt.Sprintf("Bucket: %s", resource.BucketName),
			fmt.Sprintf("Endpoint: %s", resource.Endpoint),
			fmt.Sprintf("Region: %s", resource.Region),
		)
		if resource.OwnerUserID != "" {
			lines = append(lines, fmt.Sprintf("Owner user ID: %s", resource.OwnerUserID))
		}
		if resource.ObjectLockEnabled {
			lines = append(lines,
				"Object Lock: on",
				fmt.Sprintf("Default retention: %s", describeRetention(resource.DefaultRetention)),
			)
		}
		if resource.Lifecycle != nil {
			lines = append(lines,
				fmt.Sprintf("Noncurrent versions kept for: %s", countDays(int64(resource.Lifecycle.NoncurrentVersionExpirationDays))),
				fmt.Sprintf("Incomplete multipart uploads kept for: %s", countDays(int64(resource.Lifecycle.AbortIncompleteMultipartDays))),
			)
		}
		lines = renderChanges(lines, resource.Changes)
		for _, warning := range resource.Warnings {
			lines = append(lines, fmt.Sprintf("Warning: %s", warning))
		}
	}

	for _, user := range result.SharedUsers {
		lines = append(lines,
			"",
			fmt.Sprintf("Shared user: %s", user.Name),
			fmt.Sprintf("Role: %s", user.Role),
			fmt.Sprintf("User ID: %s", user.UserID),
			fmt.Sprintf("Buckets in its policy: %d", len(user.Buckets)),
		)
		lines = renderChanges(lines, user.Changes)
		if user.AccessKeyID != "" {
			lines = append(lines,
				fmt.Sprintf("Access key ID: %s", user.AccessKeyID),
				fmt.Sprintf("Secret access key: %s", user.SecretAccessKey),
			)
		}
	}
	return lines
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

func emptyFallback(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
