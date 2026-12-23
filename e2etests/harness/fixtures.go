package harness

import "strings"

func relatedPartyEntry(orgResourceID, did, role string) map[string]any {
	if !strings.HasPrefix(did, "did:elsi:") {
		did = "did:elsi:" + did
	}
	return map[string]any{
		"id":            orgResourceID,
		"href":          orgResourceID,
		"name":          did,
		"role":          role,
		"@referredType": "Organization",
	}
}

// RelatedPartySeller builds a Seller + SellerOperator relatedParty slice using server-assigned org IDs.
func RelatedPartySeller(sellerResID, sellerOrgID, sellerOpResID, sellerOpDID string) []map[string]any {
	return []map[string]any{
		relatedPartyEntry(sellerResID, sellerOrgID, "Seller"),
		relatedPartyEntry(sellerOpResID, sellerOpDID, "SellerOperator"),
	}
}

// RelatedPartySellerAndBuyer builds Seller, SellerOperator, Buyer, and BuyerOperator relatedParty entries
// using server-assigned org IDs.
func RelatedPartySellerAndBuyer(sellerResID, sellerOrgID, sellerOpResID, sellerOpDID, buyerResID, buyerOrgID, buyerOpResID, buyerOpDID string) []map[string]any {
	return []map[string]any{
		relatedPartyEntry(sellerResID, sellerOrgID, "Seller"),
		relatedPartyEntry(sellerOpResID, sellerOpDID, "SellerOperator"),
		relatedPartyEntry(buyerResID, buyerOrgID, "Buyer"),
		relatedPartyEntry(buyerOpResID, buyerOpDID, "BuyerOperator"),
	}
}

// ProductOfferingPayload constructs a valid TMF620 productOffering creation payload.
func ProductOfferingPayload(name, lifecycleStatus string, relatedParty []map[string]any) map[string]any {
	p := map[string]any{
		"@type":           "productOffering",
		"name":            name,
		"lifecycleStatus": lifecycleStatus,
		"version":         "1.0",
	}
	if len(relatedParty) > 0 {
		p["relatedParty"] = relatedParty
	}
	return p
}

// ProductSpecificationPayload constructs a valid TMF620 productSpecification creation payload.
func ProductSpecificationPayload(name, lifecycleStatus string, relatedParty []map[string]any) map[string]any {
	p := map[string]any{
		"@type":           "productSpecification",
		"name":            name,
		"lifecycleStatus": lifecycleStatus,
		"version":         "1.0",
	}
	if len(relatedParty) > 0 {
		p["relatedParty"] = relatedParty
	}
	return p
}

// ProductOrderPayload constructs a valid TMF622 productOrder creation payload referencing an existing productOffering.
func ProductOrderPayload(description, offeringID string, relatedParty []map[string]any) map[string]any {
	p := map[string]any{
		"@type":       "productOrder",
		"description": description,
		"productOrderItem": []map[string]any{
			{
				"id":       "item-1",
				"action":   "add",
				"quantity": 1,
				"productOffering": map[string]any{
					"id":   offeringID,
					"href": offeringID,
					"name": "E2E Referenced Offering",
				},
			},
		},
	}
	if len(relatedParty) > 0 {
		p["relatedParty"] = relatedParty
	}
	return p
}

// AgreementPayload constructs a valid TMF651 agreement creation payload referencing an existing productOffering.
func AgreementPayload(name, offeringID string, engagedParty, relatedParty []map[string]any) map[string]any {
	p := map[string]any{
		"@type":         "agreement",
		"name":          name,
		"agreementType": "commercial",
		"engagedParty":  engagedParty,
		"agreementItem": []map[string]any{
			{
				"productOffering": []map[string]any{
					{
						"id":   offeringID,
						"href": offeringID,
						"name": "E2E Referenced Offering",
					},
				},
			},
		},
	}
	if len(relatedParty) > 0 {
		p["relatedParty"] = relatedParty
	}
	return p
}

// CategoryPayload constructs a valid TMF620 category creation payload.
func CategoryPayload(name string) map[string]any {
	return map[string]any{
		"@type": "category",
		"name":  name,
	}
}

// OrganizationPayload constructs a valid TMF632 organization creation payload with an ELSI identification
// and portable externalReference.name entry.
func OrganizationPayload(tradingName, elsiOrgID string) map[string]any {
	return map[string]any{
		"@type":       "organization",
		"tradingName": tradingName,
		"externalReference": []map[string]any{
			{
				"externalReferenceType": "idm_id",
				"name":                  elsiOrgID,
			},
		},
		"organizationIdentification": []map[string]any{
			{
				"identificationType": "did:elsi",
				"identificationId":   "did:elsi:" + elsiOrgID,
			},
		},
	}
}

// IndividualPayload constructs a valid TMF632 individual creation payload associated to issuingOrgID.
func IndividualPayload(givenName, familyName, issuingOrgID string) map[string]any {
	return map[string]any{
		"@type":      "individual",
		"givenName":  givenName,
		"familyName": familyName,
		"individualIdentification": []map[string]any{
			{
				"identificationType": "learcredentialemployee",
				"issuingAuthority":   issuingOrgID,
			},
		},
	}
}

// ContainsID reports whether any object in list has the given id field.
func ContainsID(list []map[string]any, id string) bool {
	for _, item := range list {
		if got, ok := item["id"].(string); ok && got == id {
			return true
		}
	}
	return false
}
