package action

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/trustattic/trustattic-cli/internal/cli"
	"github.com/trustattic/trustattic-cli/internal/client"
)

var (
	// ErrResultUnknown is returned for a write that timed out: the API may have done the work, and writes are never repeated by themselves.
	ErrResultUnknown = errors.New("the request timed out, so the result is unknown: look at the list before you try again")
	// ErrScheduleHasRun is returned when the API refuses to delete a schedule that has run.
	ErrScheduleHasRun = errors.New("the schedule has run before, so it cannot be deleted")
)

// failed wraps the error of a request that got no answer.
func failed(what string, err error) error {
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return fmt.Errorf("%s: %w", what, ErrResultUnknown)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// CheckConnection runs the connection's check and returns its report.
func CheckConnection(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) ([]byte, error) {
	resp, err := api.ConnectionCheckWithResponse(ctx, slug, id, &client.ConnectionCheckParams{})
	if err != nil {
		return nil, failed("check connection", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("check connection: %w", err)
	}
	return resp.Body, nil
}

// KeylessSetup returns the values that set up a keyless connection to the provider; the API answers 400 for a provider without keyless setup.
func KeylessSetup(ctx context.Context, api client.ClientWithResponsesInterface, slug, kind string) (client.ConnectionKeylessSetup, error) {
	resp, err := api.ConnectionKeylessGetWithResponse(ctx, slug, &client.ConnectionKeylessGetParams{ProviderKind: kind})
	if err != nil {
		return client.ConnectionKeylessSetup{}, failed("keyless setup", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return client.ConnectionKeylessSetup{}, fmt.Errorf("keyless setup: %w", err)
	}
	if resp.JSON200 == nil {
		return client.ConnectionKeylessSetup{}, errors.New("keyless setup: the answer is not JSON")
	}
	return *resp.JSON200, nil
}

// CreateConnection saves a new connection and returns it. The API answers before it contacts the provider: the status is pending.
func CreateConnection(ctx context.Context, api client.ClientWithResponsesInterface, slug string, body client.ConnectionPostJSONRequestBody) ([]byte, error) {
	resp, err := api.ConnectionPostWithResponse(ctx, slug, &client.ConnectionPostParams{}, body)
	if err != nil {
		return nil, failed("create connection", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("create connection: %w", err)
	}
	return resp.Body, nil
}

// UpdateConnection saves the name or the access data of a connection and returns it; what the body leaves out stays as it was.
func UpdateConnection(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, body client.ConnectionPutJSONRequestBody) ([]byte, error) {
	resp, err := api.ConnectionPutWithResponse(ctx, slug, id, &client.ConnectionPutParams{}, body)
	if err != nil {
		return nil, failed("update connection", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("update connection: %w", err)
	}
	return resp.Body, nil
}

// DeleteConnection removes the connection and its records from Trustattic.
func DeleteConnection(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) error {
	resp, err := api.ConnectionDeleteWithResponse(ctx, slug, id, &client.ConnectionDeleteParams{})
	if err != nil {
		return failed("delete connection", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return fmt.Errorf("delete connection: %w", err)
	}
	return nil
}

// RunSchedule runs the schedule now.
func RunSchedule(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) error {
	resp, err := api.ScheduleRunPostWithResponse(ctx, slug, id, &client.ScheduleRunPostParams{}, client.ScheduleRunPostJSONRequestBody{})
	if err != nil {
		return failed("run schedule", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return fmt.Errorf("run schedule: %w", err)
	}
	return nil
}

// SetScheduleStatus sends the schedule back as the API gave it, with only its status changed, so fields the CLI does not know are kept.
func SetScheduleStatus(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, status client.ScheduleStatus) error {
	all, err := ListAll(ctx, ScheduleFetch(api, slug, client.ScheduleGetParams{}))
	if err != nil {
		return fmt.Errorf("read schedules: %w", err)
	}
	item, err := Find(all, id.String())
	if err != nil {
		return fmt.Errorf("find schedule: %w", err)
	}
	var schedule map[string]json.RawMessage
	if err := json.Unmarshal(item, &schedule); err != nil {
		return fmt.Errorf("parse schedule: %w", err)
	}
	delete(schedule, "missing_connection_ids")
	schedule["status"] = json.RawMessage(strconv.Quote(string(status)))
	body, err := json.Marshal(schedule)
	if err != nil {
		return fmt.Errorf("encode schedule: %w", err)
	}

	resp, err := api.SchedulePutWithBodyWithResponse(ctx, slug, id, &client.SchedulePutParams{}, "application/json", bytes.NewReader(body))
	if err != nil {
		return failed("update schedule", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return fmt.Errorf("update schedule: %w", err)
	}
	return nil
}

// DeleteSchedule deletes a schedule that has never run; the API answers 409 for one that has.
func DeleteSchedule(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID) error {
	resp, err := api.ScheduleDeleteWithResponse(ctx, slug, id, &client.ScheduleDeleteParams{})
	if err != nil {
		return failed("delete schedule", err)
	}
	err = cli.CheckStatus(resp.StatusCode(), resp.Body)
	if apiErr, ok := errors.AsType[*cli.APIError](err); ok && apiErr.StatusCode == http.StatusConflict {
		return fmt.Errorf("delete schedule: %w (%w)", ErrScheduleHasRun, err)
	}
	if err != nil {
		return fmt.Errorf("delete schedule: %w", err)
	}
	return nil
}

// RestoreBackup restores the backup and returns the restore the API made.
func RestoreBackup(ctx context.Context, api client.ClientWithResponsesInterface, slug string, id uuid.UUID, body client.BackupRestorePutJSONRequestBody) ([]byte, error) {
	resp, err := api.BackupRestorePutWithResponse(ctx, slug, id, &client.BackupRestorePutParams{}, body)
	if err != nil {
		return nil, failed("restore backup", err)
	}
	if err := cli.CheckStatus(resp.StatusCode(), resp.Body); err != nil {
		return nil, fmt.Errorf("restore backup: %w", err)
	}
	return resp.Body, nil
}

// RestoreBody is the optional fields of a restore, written as `field=value` with the API's own names: disk fields (name, zone, volume_type, kms_key_id, size_gb, iops, throughput_mibps) or the database field (network_ref), not both.
func RestoreBody(pairs []string) (client.BackupRestorePutJSONRequestBody, error) {
	var disk client.BackupDiskRestoreRequest
	var database client.BackupDatabaseRestoreRequest
	var isDisk, isDatabase bool
	for _, pair := range pairs {
		key, value, ok := strings.Cut(pair, "=")
		if !ok {
			return client.BackupRestorePutJSONRequestBody{}, fmt.Errorf("%w: %q is not field=value", cli.ErrUsage, pair)
		}
		switch key {
		case "name":
			disk.Name, isDisk = &value, true
		case "zone":
			disk.Zone, isDisk = &value, true
		case "volume_type":
			disk.VolumeType, isDisk = &value, true
		case "kms_key_id":
			disk.KmsKeyId, isDisk = &value, true
		case "size_gb", "iops", "throughput_mibps":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return client.BackupRestorePutJSONRequestBody{}, fmt.Errorf("%w: %s: %w", cli.ErrUsage, key, err)
			}
			switch key {
			case "size_gb":
				disk.SizeGb = &n
			case "iops":
				disk.Iops = &n
			default:
				disk.ThroughputMibps = &n
			}
			isDisk = true
		case "network_ref":
			database.NetworkRef, isDatabase = &value, true
		default:
			return client.BackupRestorePutJSONRequestBody{}, fmt.Errorf("%w: restore has no field %q", cli.ErrUsage, key)
		}
	}

	var body client.BackupRestorePutJSONRequestBody
	if isDisk && isDatabase {
		return body, fmt.Errorf("%w: disk fields and network_ref cannot be given together", cli.ErrUsage)
	}
	if isDisk {
		body.Disk = &disk
	}
	if isDatabase {
		body.Database = &database
	}
	return body, nil
}

// NotRestorable is why a backup, as the API returned it, cannot be restored; empty when it can.
func NotRestorable(backup map[string]any) string {
	switch status, _ := backup["status"].(string); {
	case status == "FAILED":
		return "The backup failed"
	case status == "DELETED":
		return "The backup was deleted"
	case status == "MISSING":
		return "The backup is missing in the cloud"
	case status != "AVAILABLE":
		return "The backup isn't ready yet"
	case backup["restorable"] == true:
		return ""
	}
	if seen, _ := backup["last_seen_at"].(string); backup["created_internally"] == true && seen == "" {
		return "No scan has checked this backup for restore yet"
	}
	return "The connection is down or not allowed to restore this backup"
}
