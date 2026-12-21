package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	repo "github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
)

// DeleteTMFObject deletes a TMF object, first in the remote server and then locally.
func (svc *Service) DeleteTMFObject(ctx context.Context, req *Request) *Response {
	var err error
	slog.Debug("DeleteGenericObject called", slog.String("id", req.ID), slog.String("resourceName", req.ResourceName))

	// Authentication is required for delete operations
	if errorResponse := svc.requiresAuthentication(req); errorResponse != nil {
		return errorResponse
	}

	// ************************************************************************************************
	// We need the existing object to see if the user is authorised to delete it
	// ************************************************************************************************

	var existingObject *repo.TMFRecord

	// Retrieve existing object, locally or remotely
	existingObject, err = svc.getLocalOrRemoteObject(ctx, req)
	if err != nil {
		if apiErr, ok := errors.AsType[*ApiError](err); ok {
			return &Response{StatusCode: apiErr.StatusCode(), Body: apiErr}
		}
		return ErrorResponsef(http.StatusInternalServerError, "failed to get existing object for delete: %w", err)
	}

	// If nothing to delete, return 404
	if existingObject == nil {
		return ErrorResponsef(http.StatusNotFound, "object %s not found", req.ID)
	}

	// Convert to a type-safe map representation to facilitate manipulation
	existingObjectMap, err := existingObject.ToTMFObjectMap()
	if err != nil {
		return ErrorResponsef(http.StatusInternalServerError, "failed to unmarshal existing object content: %w", err)
	}

	// ************************************************************************************************
	// Before performing the action, check if the user can perform the operation on the object,
	// based on the rules defined by the user in the policy engine.
	// ************************************************************************************************

	if authorized, err := svc.checkAuthorization(svc.ruleEngine, req, existingObjectMap); !authorized {
		return ErrorResponsef(http.StatusForbidden,
			"user %s is not authorized, object: %s, error: %w",
			req.AuthUser.OrganizationIdentifier,
			existingObjectMap,
			err,
		)
	} else {
		slog.Debug("caller is authorized to delete object", "reason", err)
	}

	// ##########################################################
	// Delete the object
	// ##########################################################

	// Delete the object in the remote server, if the proxy is enabled
	if svc.proxyEnabled {
		if err := svc.tmfClient.TMFDelete(ctx, req); err != nil {
			if apiErr, ok := errors.AsType[*ApiError](err); ok {
				if apiErr.StatusCode() == http.StatusNotFound {
					// Object was already deleted upstream; evict any stale cached copy from SQLite
					if delErr := svc.storage.DeleteObject(req, req.ID, req.ResourceName); delErr != nil {
						slog.Warn("failed to evict stale local object after remote 404",
							slog.String("id", req.ID),
							slog.String("resourceName", req.ResourceName),
							slog.Any("error", delErr))
					}
				}
				return &Response{StatusCode: apiErr.StatusCode(), Body: apiErr}
			}
			return ErrorResponsef(http.StatusInternalServerError, "failed to proxy request: %w", err)
		}

		slog.Debug("Object deleted from remote server successfully", slog.String("id", req.ID), slog.String("resourceName", req.ResourceName))
	}

	// Delete the object in the local database
	if err := svc.storage.DeleteObject(req, req.ID, req.ResourceName); err != nil {
		return ErrorResponsef(http.StatusInternalServerError, "failed to delete object %s from service: %w", req.ID, err)
	}

	slog.Debug("Object deleted successfully from local database", slog.String("id", req.ID), slog.String("resourceName", req.ResourceName))

	// Send TMForum notification
	eventType := toEventType(req.ResourceName, "DeleteEvent")
	minimal := map[string]any{
		"id":    req.ID,
		"@type": req.ResourceName,
		"href":  fmt.Sprintf("/tmf-api/%s/%s/%s/%s", req.APIfamily, req.APIVersion, req.ResourceName, req.ID),
	}
	eventPayload := buildEventPayload(req, eventType, minimal)
	svc.notif.PublishEvent(req.APIfamily, eventType, eventPayload)

	return &Response{StatusCode: http.StatusNoContent}

}
