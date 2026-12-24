package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	ovhObjectLockStatusEnabled = "enabled"
	ovhRetentionGovernance     = "governance"
	ovhRetentionCompliance     = "compliance"
	ovhRetentionNone           = "none"
)

type ovhStorageLockConfiguration struct {
	Status string              `json:"status"`
	Rule   *ovhStorageLockRule `json:"rule,omitempty"`
}

type ovhStorageLockRule struct {
	Mode   string `json:"mode"`
	Period string `json:"period"`
}

// OVHcloud removes a bucket's default retention when an update leaves the rule out.
type ovhStorageLockUpdate struct {
	ObjectLock ovhStorageLockConfiguration `json:"objectLock"`
}

func validateOVHObjectLockSettings(cfg settings, provider string) error {
	retention := cfg.OVHDefaultRetention
	if cfg.OVHDefaultRetentionDays != 0 && retention == "" {
		return errors.New("--ovh-default-retention-days needs --ovh-default-retention governance or compliance")
	}
	if cfg.OVHConfirmCompliance && retention != ovhRetentionCompliance {
		return errors.New("--ovh-confirm-compliance only applies with --ovh-default-retention compliance")
	}
	if cfg.OVHObjectLock {
		if provider != providerOVH {
			return errors.New("--ovh-object-lock and ovh_object_lock require --provider ovh")
		}
		switch {
		case cfg.DeleteBucket:
			return errors.New("use either --delete or --ovh-object-lock, not both")
		case cfg.OVHRotateCredentials:
			return errors.New("use either --ovh-rotate-credentials or --ovh-object-lock, not both")
		case cfg.OVHRepairPolicies:
			return errors.New("use either --ovh-repair-policies or --ovh-object-lock, not both")
		case retention != "":
			return errors.New("--ovh-object-lock creates buckets and --ovh-default-retention changes existing ones; run them separately")
		}
	}
	if retention == "" {
		return nil
	}

	if provider != providerOVH {
		return errors.New("--ovh-default-retention requires --provider ovh")
	}
	switch {
	case cfg.DeleteBucket:
		return errors.New("use either --delete or --ovh-default-retention, not both")
	case cfg.OVHRotateCredentials:
		return errors.New("use either --ovh-rotate-credentials or --ovh-default-retention, not both")
	case cfg.OVHRepairPolicies:
		return errors.New("use either --ovh-repair-policies or --ovh-default-retention, not both")
	case len(cfg.OVHSharedUsers) > 0:
		return errors.New("use either --ovh-shared-user or --ovh-default-retention, not both")
	}
	switch retention {
	case ovhRetentionNone:
		if cfg.OVHDefaultRetentionDays != 0 {
			return errors.New("--ovh-default-retention none removes the default retention and takes no --ovh-default-retention-days")
		}
	case ovhRetentionGovernance, ovhRetentionCompliance:
		if cfg.OVHDefaultRetentionDays < 1 {
			return fmt.Errorf("--ovh-default-retention %s needs --ovh-default-retention-days of at least 1", retention)
		}
	default:
		return fmt.Errorf("--ovh-default-retention must be governance, compliance or none, got %q", cfg.OVHDefaultRetention)
	}
	if retention == ovhRetentionCompliance && !cfg.DryRun && !cfg.OVHConfirmCompliance {
		return errors.New("a compliance default retention locks every new object version so that nobody can delete it or shorten its retention until that ends, and the lock can't be undone; check the plan with --dry-run, then run again with --ovh-confirm-compliance")
	}
	return nil
}

func ovhObjectLockOn(lock *ovhStorageLockConfiguration) bool {
	return lock != nil && strings.EqualFold(strings.TrimSpace(lock.Status), ovhObjectLockStatusEnabled)
}

func ovhRetentionRule(cfg settings) *ovhStorageLockRule {
	if cfg.OVHDefaultRetention == ovhRetentionNone {
		return nil
	}
	return &ovhStorageLockRule{Mode: cfg.OVHDefaultRetention, Period: fmt.Sprintf("P%dD", cfg.OVHDefaultRetentionDays)}
}

func sameOVHRetentionRule(current, desired *ovhStorageLockRule) bool {
	if current == nil || desired == nil {
		return current == nil && desired == nil
	}
	return strings.EqualFold(current.Mode, desired.Mode) && strings.EqualFold(current.Period, desired.Period)
}

func ovhRetentionResult(rule *ovhStorageLockRule) *defaultRetentionResult {
	if rule == nil {
		return nil
	}
	result := &defaultRetentionResult{Mode: strings.ToLower(rule.Mode)}
	if days, ok := ovhRetentionDays(rule.Period); ok {
		result.Days = days
	} else {
		result.Period = rule.Period
	}
	return result
}

func ovhRetentionDays(period string) (int, bool) {
	digits, ok := strings.CutPrefix(strings.ToUpper(strings.TrimSpace(period)), "P")
	if !ok {
		return 0, false
	}
	digits, ok = strings.CutSuffix(digits, "D")
	if !ok {
		return 0, false
	}
	days, err := strconv.Atoi(digits)
	if err != nil || days < 1 {
		return 0, false
	}
	return days, true
}

func describeRetention(retention *defaultRetentionResult) string {
	switch {
	case retention == nil:
		return ovhRetentionNone
	case retention.Days > 0:
		return fmt.Sprintf("%s, %s", retention.Mode, countDays(int64(retention.Days)))
	default:
		return fmt.Sprintf("%s, %s", retention.Mode, retention.Period)
	}
}

type ovhRetentionPlan struct {
	bucket   string
	resource resourceResult
	update   bool
}

// Every bucket is read and checked before the first update, so a bucket without Object Lock refuses
// the run with nothing changed.
func setOVHDefaultRetention(ctx context.Context, cfg settings, targets []provisionTarget, result provisionResult) (provisionResult, error) {
	client, err := newOVHAPIClient(cfg)
	if err != nil {
		return provisionResult{}, err
	}
	endpoint := effectiveOVHS3Endpoint(cfg)
	desired := ovhRetentionRule(cfg)
	if desired != nil && desired.Mode == ovhRetentionCompliance && !cfg.DryRun && !cfg.OVHConfirmCompliance {
		return provisionResult{}, errors.New("refusing to set a compliance default retention without --ovh-confirm-compliance")
	}

	plans := make([]ovhRetentionPlan, 0, len(targets))
	for _, target := range targets {
		container, owner, err := findOVHBucketOwner(ctx, client, cfg, target.Bucket)
		if err != nil {
			var notFound bucketNotFoundError
			if errors.As(err, &notFound) {
				return provisionResult{}, err
			}
			return provisionResult{}, fmt.Errorf("failed to find OVH user for bucket %q before setting its default retention: %w", target.Bucket, err)
		}
		if !ovhObjectLockOn(container.ObjectLock) {
			return provisionResult{}, fmt.Errorf("refusing to set a default retention on OVH bucket %q: it has no Object Lock, which OVHcloud only turns on when it creates a bucket", target.Bucket)
		}

		current := container.ObjectLock.Rule
		plan := ovhRetentionPlan{
			bucket: target.Bucket,
			resource: resourceResult{
				BucketName:        target.Bucket,
				Endpoint:          endpoint,
				Region:            cfg.Region,
				OwnerUserID:       strconv.FormatInt(owner.ID, 10),
				VersioningEnabled: container.Versioning != nil && strings.EqualFold(strings.TrimSpace(container.Versioning.Status), ovhVersioningStatusEnabled),
				EncryptionEnabled: container.Encryption != nil && container.Encryption.SSEAlgorithm == ovhStorageEncryptionAlgorithmAES256,
				ObjectLockEnabled: true,
				DefaultRetention:  ovhRetentionResult(desired),
			},
			update: !sameOVHRetentionRule(current, desired),
		}
		if plan.update {
			plan.resource.Changes = []string{describeOVHRetentionChange(ovhRetentionResult(current), ovhRetentionResult(desired))}
		}
		plans = append(plans, plan)
	}

	if !cfg.DryRun {
		for _, plan := range plans {
			if !plan.update {
				continue
			}
			body := ovhStorageLockUpdate{ObjectLock: ovhStorageLockConfiguration{Status: ovhObjectLockStatusEnabled, Rule: desired}}
			if err := client.PutWithContext(ctx, ovhRegionStoragePath(cfg, plan.bucket), body, nil); err != nil {
				return provisionResult{}, fmt.Errorf("failed to set the default retention of OVH bucket %q: %w", plan.bucket, err)
			}
		}
	}

	changed := false
	for _, plan := range plans {
		changed = changed || plan.update
		result.Resources = append(result.Resources, plan.resource)
	}
	result.Changed = &changed
	return result, nil
}

func describeOVHRetentionChange(current, desired *defaultRetentionResult) string {
	switch {
	case desired == nil:
		return fmt.Sprintf("remove the default retention (%s); object versions it has locked stay locked until their retention ends", describeRetention(current))
	case desired.Mode == ovhRetentionCompliance:
		return fmt.Sprintf("set the default retention to %s: every new object version is locked for that long, and nobody can delete it or shorten its retention", describeRetention(desired))
	case current == nil:
		return fmt.Sprintf("set the default retention to %s", describeRetention(desired))
	default:
		return fmt.Sprintf("change the default retention from %s to %s", describeRetention(current), describeRetention(desired))
	}
}
