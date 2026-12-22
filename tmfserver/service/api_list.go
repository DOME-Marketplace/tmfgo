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

	// Check if the user wants diagnostic information, which is specified in the query string as '?diagnostic=true'
	// This is not standard TMF, we use it to report on quality of data
	diagnostic := req.QueryParams.Has("diagnostic")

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

	// If the user specified explicitly limit=0, return an empty list. This may be used to test the API without returning all the objects.
	if userLimit == 0 {
		return &Response{StatusCode: http.StatusOK, Body: []repo.TMFObjectMap{}}
	}

	// Parse field selection parameters, which are the fields to be returned in the response.
	fieldsParam, _ := req.QueryParams["fields"]
	fieldSet := svc.parseFieldsParam(fieldsParam)

	var responseData []repo.TMFObjectMap
	var responseHeaders map[string]string
	var errorResponse *Response

	// Retrieve objects (Remote or Local)
	if svc.proxyEnabled {
		// Only serve directly from local SQLite when RetrieveLocalFirst is enabled,
		// the resource is public (RetrieveAll only syncs public resources), diagnostic
		// mode is not requested, and at least one sync pass has completed for it.
		if svc.Features.RetrieveLocalFirst && resDef.Public && !diagnostic && svc.isResourceSynced(resDef.Name) {

			responseData, responseHeaders, errorResponse = svc.listLocalObjects(req, userLimit, userOffset, fieldSet)
			if errorResponse != nil {
				return errorResponse
			}

		} else {

			var err error
			var diagnosticObjects []repo.ValidationResult
			responseData, responseHeaders, diagnosticObjects, err = svc.listRemoteObjects(ctx, req, userLimit, userOffset, fieldSet, true)
			if err != nil {
				return ErrorResponsef(http.StatusInternalServerError, "failed to proxy request: %w", err)
			}
			if diagnostic && len(diagnosticObjects) > 0 {
				return &Response{StatusCode: http.StatusOK, Headers: responseHeaders, Body: diagnosticObjects}
			}

		}

	} else {
		responseData, responseHeaders, errorResponse = svc.listLocalObjects(req, userLimit, userOffset, fieldSet)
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
