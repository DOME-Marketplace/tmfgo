package service

import (
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"log/slog"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/internal/errl"
	"github.com/DOME-Marketplace/tmfgo/internal/jsone"
	repo "github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
	"github.com/google/uuid"
)

// requiresAuthentication checks if the user is authenticated in the request.
func (svc *Service) requiresAuthentication(req *Request) *Response {
	if !req.AuthUser.IsAuthenticated {
		return ErrorResponsef(http.StatusUnauthorized, "user not authenticated")
	}
	return nil
}

// parseRequestBodyForCreateAndReplace parses the JSON body from the CREATE request into a TMFObjectMap.
func (svc *Service) parseRequestBodyForCreateAndReplace(req *Request) (repo.TMFObjectMap, *Response) {

	// Make sure the resource is supported
	res := config.ResourceDefinition(req.ResourceName)
	if res == nil {
		return nil, ErrorResponsef(http.StatusBadRequest, "resource type %s not supported", req.ResourceName)
	}

	incomingObjectMap, err := repo.NewClientTMFObjectMapFromBytes(req.ResourceName, req.Body)
	if err != nil {
		return nil, ErrorResponsef(http.StatusBadRequest, "failed to bind request body: %w", errl.Error(err))
	}
	return incomingObjectMap, nil
}

// parseRequestBodyForUpdate parses the JSON body from the UPDATE request into a TMFObjectMap.
func (svc *Service) parseRequestBodyForUpdate(req *Request) (repo.TMFObjectMap, *Response) {

	// Make sure the resource is supported
	res := config.ResourceDefinition(req.ResourceName)
	if res == nil {
		return nil, ErrorResponsef(http.StatusBadRequest, "resource type %s not supported", req.ResourceName)
	}

	var incomingObjectMap repo.TMFObjectMap
	err := jsone.Unmarshal(req.Body, &incomingObjectMap)
	if err != nil {
		return nil, ErrorResponsef(http.StatusBadRequest, "failed to bind request body: %w", errl.Error(err))
	}

	return incomingObjectMap, nil
}

// authorizeAction calls the PDP to check if the user is authorized for the current request.
func (svc *Service) authorizeAction(req *Request, obj repo.TMFObjectMap) *Response {
	if authorized, err := svc.checkAuthorization(svc.ruleEngine, req, obj); !authorized {
		return ErrorResponsef(http.StatusForbidden,
			"user %s is not authorized, object: %s, error: %w",
			req.AuthUser.OrganizationIdentifier,
			obj,
			err,
		)
	}
	slog.Debug("caller is authorized", "action", req.Action, "resource", req.ResourceName)
	return nil
}

// applyAttributeSelection filters the fields of a TMFObjectMap based on the fieldSet.
func (svc *Service) applyAttributeSelection(obj repo.TMFObjectMap, fieldSet map[string]bool) repo.TMFObjectMap {
	if len(fieldSet) == 0 {
		return obj
	}

	filteredObjectMap := make(map[string]any, 10)
	for key := range fieldSet {
		if val, ok := obj[key]; ok {
			filteredObjectMap[key] = val
		}
	}
	return filteredObjectMap
}

// parsePaginationParams extracts limit and offset from query parameters with defaults limit=10, offset=0
func (svc *Service) parsePaginationParams(req *Request) (limit int, offset int, err error) {
	limit = 10
	offset = 0

	if val := req.QueryParams.Get("limit"); val != "" {
		i, err := strconv.Atoi(val)
		if err != nil {
			return 0, 0, fmt.Errorf("failed to parse limit: %w", err)
		}
		limit = i
	}

	if val := req.QueryParams.Get("offset"); val != "" {
		i, err := strconv.Atoi(val)
		if err != nil {
			return 0, 0, fmt.Errorf("failed to parse offset: %w", err)
		}
		offset = i
	}
	return
}

// parseFieldsParam parses the 'fields' query parameter into a field set.
func (svc *Service) parseFieldsParam(fields []string) map[string]bool {
	if len(fields) == 0 {
		return nil
	}

	// Minimum set of fields that we will return, even if "none" is specified
	fieldSet := map[string]bool{
		"id":              true,
		"href":            true,
		"lastUpdate":      true,
		"version":         true,
		"@type":           true,
		"lifecycleStatus": true,
	}

	// Check if the first field is "none"
	if fields[0] == "none" {
		return fieldSet
	}

	// Add the user specified fields
	for _, f := range fields {
		fieldSet[strings.TrimSpace(f)] = true
	}
	return fieldSet
}

func validateResourceAndAction(resourceName string, action HttpAction, obj repo.TMFObjectMap) (*config.Resource, *config.Action, *Response) {
	resDef := config.ResourceDefinition(resourceName)
	if resDef == nil {
		return nil, nil, ErrorResponsef(http.StatusBadRequest, "resource %s unknown", resourceName)
	}

	actDef := resDef.ActionDefinition(string(action))
	if actDef == nil {
		return nil, nil, ErrorResponsef(http.StatusBadRequest, "action %s not supported for resource %s", action, resDef.Name)
	}

	for _, requiredField := range actDef.Required {
		if _, ok := obj[requiredField]; !ok {
			return nil, nil, ErrorResponsef(http.StatusBadRequest, "missing required field: %s", requiredField)
		}
	}

	return resDef, actDef, nil
}

func (svc *Service) checkOfferingLaunchPermission(req *Request, resDef *config.Resource, obj repo.TMFObjectMap) *Response {
	if !svc.Features.OfferingLaunchOnlyByAdmin {
		return nil
	}
	if strings.EqualFold(resDef.Name, config.ProductOffering) && strings.EqualFold(obj.LifecycleStatus(), "Launched") {
		if !repo.SameOrganizations(req.AuthUser.OrganizationIdentifier, svc.ServerOperatorDid) {
			return ErrorResponsef(http.StatusForbidden, "offering launch is only allowed by admin")
		}
	}
	return nil
}

func (svc *Service) resolveOrganizationRef(ctx context.Context, orgIdentifier string) (repo.RelatedPartyRef, *Response) {
	bare := strings.TrimPrefix(strings.TrimSpace(orgIdentifier), "did:elsi:")
	if bare == "" {
		return repo.RelatedPartyRef{}, ErrorResponsef(http.StatusBadRequest, "organization identifier is empty")
	}
	did := "did:elsi:" + bare

	orgReq := &Request{
		Method:       http.MethodGet,
		Action:       ActionLIST,
		APIfamily:    "party",
		APIVersion:   "v4",
		ResourceName: config.Organization,
		QueryParams:  url.Values{"externalReference.name": {bare}, "limit": {"1"}},
	}

	objs, _, errResp := svc.listLocalObjects(orgReq)
	if errResp != nil {
		return repo.RelatedPartyRef{}, errResp
	}

	if len(objs) == 0 && svc.proxyEnabled && svc.tmfClient != nil {
		var err error
		objs, _, _, err = svc.listRemoteObjects(ctx, orgReq, false)
		if err != nil {
			return repo.RelatedPartyRef{}, ErrorResponsef(http.StatusBadGateway, "failed to retrieve organization %s from remote server: %w", did, err)
		}
	}

	if len(objs) == 0 || objs[0].ID() == "" {
		return repo.RelatedPartyRef{}, ErrorResponsef(http.StatusBadRequest, "organization %s does not exist", did)
	}

	id := objs[0].ID()
	href := objs[0].Href()
	if href == "" {
		href = id
	}
	return repo.RelatedPartyRef{ID: id, Href: href, DID: did}, nil
}

func (svc *Service) resolveServerOperatorRef(ctx context.Context) (repo.RelatedPartyRef, *Response) {
	svc.serverOpMu.RLock()
	id := svc.serverOpTMFID
	svc.serverOpMu.RUnlock()
	if id != "" {
		did := svc.ServerOperatorDid
		if did == "" {
			did = svc.ServerOperatorOrganizationIdentifier
		}
		if did != "" && !strings.HasPrefix(did, "did:elsi:") {
			did = "did:elsi:" + did
		}
		return repo.RelatedPartyRef{ID: id, Href: id, DID: did}, nil
	}

	ref, errResp := svc.resolveOrganizationRef(ctx, svc.ServerOperatorOrganizationIdentifier)
	if errResp != nil {
		return repo.RelatedPartyRef{}, errResp
	}

	svc.serverOpMu.Lock()
	svc.serverOpTMFID = ref.ID
	svc.serverOpMu.Unlock()

	return ref, nil
}

func (svc *Service) ensureSellerInfo(ctx context.Context, sellerOrgID string, obj repo.TMFObjectMap) *Response {
	if obj.IsOrganization() || obj.IsIndividual() {
		return nil
	}

	// Return if both Seller & SellerOperator provided, we will verify later that they exist
	objSeller, objSellerOperator, _ := obj.GetSellerInfo("v4")
	if objSeller != "" && objSellerOperator != "" {
		return nil
	}

	var (
		sellerRef   repo.RelatedPartyRef
		serverOpRef repo.RelatedPartyRef
		errResp     *Response
	)
	if repo.SameOrganizations(sellerOrgID, svc.ServerOperatorOrganizationIdentifier) {
		serverOpRef, errResp = svc.resolveServerOperatorRef(ctx)
		if errResp != nil {
			return errResp
		}
		sellerRef = serverOpRef
	} else {
		sellerRef, errResp = svc.resolveOrganizationRef(ctx, sellerOrgID)
		if errResp != nil {
			return errResp
		}
		serverOpRef, errResp = svc.resolveServerOperatorRef(ctx)
		if errResp != nil {
			return errResp
		}
	}

	if err := obj.SetSellerInfoWithRefs(serverOpRef, sellerRef, "v4"); err != nil {
		return ErrorResponsef(http.StatusInternalServerError, "failed to set default seller info: %w", err)
	}
	return nil
}

// verifyObjectOnCreate validates and enriches a TMF object for POST/CREATE requests.
// It runs in three phases:
//  1. Local validation (fail-fast, no I/O)
//  2. Metadata normalization & enrichment
//  3. External/DB reference verification
func (svc *Service) verifyObjectOnCreate(ctx context.Context, req *Request, incomingObjMap repo.TMFObjectMap) *Response {
	// --- Phase 1: Local validation ---
	resDef, actDef, errResp := validateResourceAndAction(req.ResourceName, req.Action, incomingObjMap)
	if errResp != nil {
		return errResp
	}

	// When proxying, id and href are assigned by the remote server.
	if svc.proxyEnabled {
		if incomingObjMap.ID() != "" {
			return ErrorResponsef(http.StatusBadRequest, "id can never be specified by the user")
		}
		if incomingObjMap.Href() != "" {
			return ErrorResponsef(http.StatusBadRequest, "href can never be specified by the user")
		}
	}

	// Validate caller-provided relatedParty / engagedParty entries before auto-populating Seller info.
	if err := incomingObjMap.ValidateRelatedPartyEntries(req.APIVersion); err != nil {
		return ErrorResponsef(http.StatusBadRequest, "%w", err)
	}

	if errResp := svc.checkOfferingLaunchPermission(req, resDef, incomingObjMap); errResp != nil {
		return errResp
	}

	// --- Phase 2: Metadata normalization & enrichment ---
	incomingObjMap.SetType(resDef.Name)

	offline := !svc.proxyEnabled
	if offline {
		var id string
		if incomingObjMap.IsOrganization() {
			identificationId, err := incomingObjMap.ELSIOrganizationIdentification()
			if err != nil {
				return ErrorResponsef(http.StatusBadRequest, "organizationIdentification is required in organization object")
			}
			if !strings.HasPrefix(identificationId, "did:elsi:") {
				incomingObjMap.SetELSIOrganizationIdentification(identificationId)
				identificationId = "did:elsi:" + identificationId
			}
			id = fmt.Sprintf("urn:ngsi-ld:organization:%s", identificationId)
		} else {
			id = fmt.Sprintf("urn:ngsi-ld:%s:%s", ToKebabCase(resDef.Name), uuid.NewString())
		}
		incomingObjMap.SetID(id)
		incomingObjMap.SetHref(id)
	}

	if errResp := svc.ensureSellerInfo(ctx, req.AuthUser.OrganizationIdentifier, incomingObjMap); errResp != nil {
		return errResp
	}

	// Set the lifecycleStatus to the initial one, if the user did not specify it
	if actDef.HasField("lifecycleStatus") && incomingObjMap.LifecycleStatus() == "" {
		if baseStatus, ok := LifecycleStatusMandatory[resDef.Name]; ok {
			incomingObjMap.SetLifecycleStatus(baseStatus)
		}
	}

	// Always set authoritative lastUpdate (resources without native lastUpdate get proper @schemaLocation).
	incomingObjMap.SetLastUpdateNow()

	if actDef.HasField("lastModified") {
		incomingObjMap.SetLastModifiedNow()
	}

	if actDef.HasField("version") && incomingObjMap.Version() == "" {
		incomingObjMap.SetVersion("0.1")
	}

	// TODO: verify if we need to set the schema unconditionally
	if incomingObjMap.SchemaLocation() == "" {
		incomingObjMap.SetDefaultSchemaLocation(resDef)
	}

	// --- Phase 3: External/DB reference verification ---
	if errResp := svc.verifyReferencedHrefs(ctx, req, incomingObjMap); errResp != nil {
		return errResp
	}

	return nil
}

// verifyObjectOnReplace validates a trusted admin/replication PUT/REPLACE request.
// It uses the CREATE schema definition (since PUT creates/replaces a full object),
// preserves caller-supplied fields such as href, lastUpdate, Seller info, and @schemaLocation,
// and skips offering-launch and nested href existence checks.
func (svc *Service) verifyObjectOnReplace(req *Request, incomingObjMap repo.TMFObjectMap) *Response {
	// --- Phase 1: Local validation ---
	resDef, _, errResp := validateResourceAndAction(req.ResourceName, ActionCREATE, incomingObjMap)
	if errResp != nil {
		return errResp
	}

	// If the 'id' was specified both in the URL and inside the body, they MUST be the same
	bodyID := incomingObjMap.ID()
	if req.ID != "" && bodyID != "" && bodyID != req.ID {
		return ErrorResponsef(http.StatusBadRequest, "id in body does not match id in request")
	}
	id := req.ID
	if id == "" {
		id = bodyID
	}
	if id == "" {
		return ErrorResponsef(http.StatusBadRequest, "id is required for replace")
	}

	if err := incomingObjMap.ValidateRelatedPartyEntries(req.APIVersion); err != nil {
		return ErrorResponsef(http.StatusBadRequest, "%w", err)
	}

	// --- Phase 2: Metadata normalization (preserving trusted caller fields) ---
	incomingObjMap.SetType(resDef.Name)
	incomingObjMap.SetID(id)
	if incomingObjMap.Href() == "" {
		incomingObjMap.SetHref(id)
	}

	objSeller, objSellerOperator, _ := incomingObjMap.GetSellerInfo("v4")
	if objSeller == "" || objSellerOperator == "" {
		if err := incomingObjMap.SetSellerInfo(svc.ServerOperatorDid, req.AuthUser.OrganizationIdentifier, "v4"); err != nil {
			return ErrorResponsef(http.StatusInternalServerError, "failed to set default seller info: %w", err)
		}
	}

	if incomingObjMap.LastUpdate() == "" {
		incomingObjMap.SetLastUpdateNow()
	}

	if incomingObjMap.SchemaLocation() == "" {
		incomingObjMap.SetDefaultSchemaLocation(resDef)
	}

	return nil
}

// verifyObjectOnUpdate validates and enriches a TMF object for PATCH/UPDATE requests.
// It runs in three phases:
//  1. Local validation (fail-fast, no I/O)
//  2. Metadata normalization & enrichment
//  3. External/DB reference verification
func (svc *Service) verifyObjectOnUpdate(ctx context.Context, req *Request, incomingObjMap repo.TMFObjectMap) *Response {
	// --- Phase 1: Local validation ---
	resDef, actDef, errResp := validateResourceAndAction(req.ResourceName, req.Action, incomingObjMap)
	if errResp != nil {
		return errResp
	}

	// Specifying an id in the body that does not match the one in the request is a hard error.
	bodyID := incomingObjMap.ID()
	if bodyID != "" && bodyID != req.ID {
		return ErrorResponsef(http.StatusBadRequest, "id in body does not match id in request")
	}

	// Strip non-patchable fields. lastUpdate is discarded here so the server sets the authoritative timestamp below.
	for _, field := range []string{"id", "href", "lastUpdate", "@type", "@baseType"} {
		if _, ok := incomingObjMap[field]; ok {
			slog.Warn("non-patchable field", "field", field)
			delete(incomingObjMap, field)
		}
	}

	if errResp := svc.checkOfferingLaunchPermission(req, resDef, incomingObjMap); errResp != nil {
		return errResp
	}

	if err := incomingObjMap.ValidateRelatedPartyEntries(req.APIVersion); err != nil {
		return ErrorResponsef(http.StatusBadRequest, "%w", err)
	}

	// --- Phase 2: Metadata normalization & enrichment ---
	if actDef.HasField("lastModified") {
		incomingObjMap.SetLastModifiedNow()
	}

	// Always set authoritative lastUpdate (resources without native lastUpdate get Tracked* @schemaLocation).
	incomingObjMap.SetLastUpdateNow()

	if incomingObjMap.SchemaLocation() == "" {
		incomingObjMap.SetDefaultSchemaLocation(resDef)
	}

	// --- Phase 3: External/DB reference verification ---
	if errResp := svc.verifyReferencedHrefs(ctx, req, incomingObjMap); errResp != nil {
		return errResp
	}

	return nil
}

// mergeRFC7396 implements JSON Merge Patch (RFC 7396) to merge a patch object into a target object.
func (svc *Service) mergeRFC7396(target, patch map[string]any) {
	for k, v := range patch {
		if v == nil {
			delete(target, k)
			continue
		}

		vMap, vIsMap := v.(map[string]any)
		if vIsMap {
			if existingChild, ok := target[k]; ok {
				if existingChildMap, ok2 := existingChild.(map[string]any); ok2 {
					svc.mergeRFC7396(existingChildMap, vMap)
					target[k] = existingChildMap
					continue
				}
			}
			target[k] = vMap
			continue
		}
		target[k] = v
	}
}
