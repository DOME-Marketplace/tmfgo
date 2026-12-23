package service

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/DOME-Marketplace/tmfgo/config"
	repo "github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
)

// ListTMFObjects retrieves all TMF objects of a given type.
func (svc *Service) ListTMFObjects(ctx context.Context, req *Request) *Response {
	if !req.HealthRequest {
		slog.Debug("ListGenericObjects called", slog.String("resourceName", req.ResourceName), slog.String("queryParams", req.QueryParams.Encode()))
	}

	// Make sure the resource is supported
	resDef := config.ResourceDefinition(req.ResourceName)
	if resDef == nil {
		return ErrorResponsef(http.StatusBadRequest, "resource type %s not supported", req.ResourceName)
	}

	// If the user is not authenticated, and the resource is public,add the "lifecycleStatus=Launched" filter
	if !req.AuthUser.IsAuthenticated {
		if !resDef.Public {
			// Reject unauthenticated request to non-public objects
			return ErrorResponsef(http.StatusUnauthorized, "unauthenticated request to non-public resource %s", req.ResourceName)
		}

		// Add the "lifecycleStatus=Launched" filter for regular public resources
		// (special public resources category and organization are always publicly readable/listable).
		isAlwaysPublicSpecial := strings.EqualFold(req.ResourceName, config.Category) || strings.EqualFold(req.ResourceName, config.Organization)
		if !isAlwaysPublicSpecial && resDef.HasField("lifecycleStatus") {
			req.QueryParams.Set("lifecycleStatus", "Launched")
		}
	}

	// Parse pagination parameters
	userLimit, userOffset, err := svc.parsePaginationParams(req)
	if err != nil {
		return ErrorResponsef(http.StatusBadRequest, "failed to parse pagination parameters: %w", err)
	}
	if userLimit < 0 {
		return ErrorResponsef(http.StatusBadRequest, "limit must be non-negative")
	}
	if userOffset < 0 {
		return ErrorResponsef(http.StatusBadRequest, "offset must be non-negative")
	}

	var responseData []repo.TMFObjectMap
	var responseHeaders map[string]string
	var errorResponse *Response

	// Retrieve objects (Remote or Local)
	if svc.proxyEnabled {
		// Only serve directly from local SQLite when RetrieveLocalFirst is enabled,
		// the resource is public (RetrieveAll only syncs public resources), and at
		// least one sync pass has completed for it.
		if svc.Features.RetrieveLocalFirst && resDef.Public && svc.isResourceSynced(resDef.Name) {

			responseData, responseHeaders, errorResponse = svc.listLocalObjects(req)
			if errorResponse != nil {
				return errorResponse
			}

		} else {

			var err error
			responseData, responseHeaders, _, err = svc.listRemoteObjects(ctx, req, true)
			if err != nil {
				return ErrorResponsef(http.StatusInternalServerError, "failed to proxy request: %w", err)
			}

		}

	} else {
		responseData, responseHeaders, errorResponse = svc.listLocalObjects(req)
		if errorResponse != nil {
			return errorResponse
		}
	}

	return &Response{
		StatusCode: http.StatusOK,
		Headers:    responseHeaders,
		Body:       responseData,
	}
}
