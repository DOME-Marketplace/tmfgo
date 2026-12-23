package service

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"time"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/internal/errl"
)

// ScheduleRetrieveAll starts a background goroutine that calls RetrieveAll periodically.
// This is useful for populating the database with TMF objects from the remote server.
//
// It uses the following logic to determine when to call RetrieveAll:
// - If deleteInvalid is true, it will delete any invalid objects it finds.
// - It will call RetrieveAll at the beginning and every 15 minutes thereafter.
func (svc *Service) ScheduleRetrieveAll(deleteInvalid bool) {
	if !svc.proxyEnabled || svc.tmfClient == nil {
		slog.Debug("skipping ScheduleRetrieveAll: proxy is not enabled")
		return
	}
	go func() {
		for {
			// Retrieve all public resources at the beginning and every 15 minutes
			err := svc.RetrieveAll(context.Background(), deleteInvalid)
			if err != nil {
				slog.Error("failed to retrieve all product offerings", "error", err)
			}
			time.Sleep(15 * time.Minute)
		}
	}()
}

// RetrieveAll retrieves all public TMF objects, causing them to be stored locally in the DB.
// For invalid objects, it prints the errors and the object id.  If deleteInvalid is true, it will also attempt to delete the object.
// It will skip Categories and Catalogs even if deleteInvalid is true.
func (svc *Service) RetrieveAll(ctx context.Context, deleteInvalid bool) error {
	if !svc.proxyEnabled || svc.tmfClient == nil {
		return errl.Errorf("proxy is not enabled")
	}

	totalNumber := 0
	totalInvalidObjects := 0

	type counts struct {
		valid   int
		invalid int
	}

	summaryCounts := make(map[string]counts)

	for _, resource := range config.TMFResources() {

		// Skip non-public resources
		if !resource.Public {
			continue
		}

		// Create a Request object for listing all of the specified resource
		req := &Request{
			Method:       "GET",
			Action:       ActionLIST,
			APIfamily:    resource.ApiFamily,
			APIVersion:   "v4",
			ResourceName: resource.Name,
			QueryParams: url.Values{
				"limit": []string{"-1"}, // limit=-1 means no limit
			},
		}

		slog.Info("Retrieve All", "resource", resource.Name)

		// Retrieve all objects (limit=-1 means no limit)
		receivedObjects, _, invalidObjects, err := svc.listRemoteObjects(ctx, req, false)
		if err != nil {
			slog.Error("Failed to retrieve objects", "error", err, "resource", resource.Name)
			continue
		}
		svc.markResourceSynced(resource.Name)

		if len(invalidObjects) == 0 {
			slog.Info("Retrieved objects", "resourceName", resource.Name, "valid", len(receivedObjects))
		} else {
			slog.Error("Retrieved objects", "resourceName", resource.Name, "valid", len(receivedObjects), "invalid", len(invalidObjects))
		}

		summaryCounts[resource.Name] = counts{
			valid:   len(receivedObjects),
			invalid: len(invalidObjects),
		}
		totalNumber += len(receivedObjects)
		totalInvalidObjects += len(invalidObjects)

		if len(invalidObjects) > 0 {

			// Iterate through validation results and print the errors
			for _, vr := range invalidObjects {

				// Temporary logs to detect if catalog objects are being detected as invalid
				if resource.Name == config.Catalog {
					slog.Error("Catalog object detected as invalid (not deleting it)", "object_id", vr.ObjectID)
				}

				// Delete the offending object if deleteInvalid is true, but don't delete categories or catalogs
				if deleteInvalid && (resource.Name != config.Category) && (resource.Name != config.Catalog) {
					if vr.ObjectID == "" {
						slog.Error("cannot delete invalid object with empty ID", "resourceName", req.ResourceName)
					} else {
						delReq := *req
						delReq.ID = vr.ObjectID
						slog.Warn("delete invalid object", "resourceName", req.ResourceName, "id", vr.ObjectID)
						if err := svc.tmfClient.TMFDelete(ctx, &delReq); err != nil {
							slog.Error("failed to delete invalid object", "error", err, "resourceName", req.ResourceName, "id", vr.ObjectID)
						}
					}

					// Print a useful message for each validation error
					for _, valError := range vr.Errors {
						fmt.Printf("    Reason: %s %s %s\n", valError.Field, valError.Message, valError.Code)
					}

				} else {

					fmt.Printf("##### Invalid object not deleted: %s %s\n", req.ResourceName, vr.ObjectID)

					// Print a useful message for each validation error
					for _, valError := range vr.Errors {
						fmt.Printf("    Reason: %s %s %s\n", valError.Field, valError.Message, valError.Code)
					}
				}
			}
		}

	}

	slog.Info("Retrieved All", "valid", totalNumber, "invalid", totalInvalidObjects)
	for resource, c := range summaryCounts {
		fmt.Printf("%s valid: %d, invalid: %d\n", resource, c.valid, c.invalid)
	}

	return nil
}
