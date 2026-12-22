package private_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/DOME-Marketplace/tmfgo/e2etests/harness"
)

func TestProductOrder_CTK(t *testing.T) {
	harness.RunForModes(t, func(t *testing.T, env *harness.Env) {
		env.EnsureActorOrganizations(t)
		ctx := context.Background()
		c := env.Client
		s := harness.NewScenario(t, "TMF622 productOrder CTK (private)", env.Mode)
		const (
			apiFamily = "productOrderingManagement"
			resource  = "productOrder"
		)

		var offeringID string
		s.RequireStep("POST prerequisite productOffering -> 201", func(st *harness.Step) {
			offeringName := fmt.Sprintf("e2e-ctk-%s-order-offering", env.RunID)
			creator := env.Actors.SellerLEAR
			var sellerParties []map[string]any
			if env.Config.Features.OfferingLaunchOnlyByAdmin {
				creator = env.Actors.ServerOperatorLEAR
				sellerParties = env.RelatedPartySeller(t)
			}
			resp, obj, err := c.Create(ctx, creator, "productCatalogManagement", "productOffering", harness.ProductOfferingPayload(offeringName, "Launched", sellerParties))
			if !st.NoError(err) || !st.Status(resp.StatusCode, http.StatusCreated) {
				st.Fail("body: %s", resp.String())
				return
			}
			offeringID, _ = obj["id"].(string)
			st.NonEmpty("id", offeringID)
		})

		parties := env.RelatedPartySellerAndBuyer(t)
		initialDesc := fmt.Sprintf("e2e-ctk-%s-order-initial", env.RunID)
		updatedDesc := fmt.Sprintf("e2e-ctk-%s-order-updated", env.RunID)
		var targetID string

		s.Step("POST productOrder as Anonymous -> 401", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, env.Actors.Anonymous, apiFamily, resource, harness.ProductOrderPayload(initialDesc, offeringID, parties))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusUnauthorized)
			}
		})
		s.Step("LIST productOrder as Anonymous -> 401", func(st *harness.Step) {
			resp, _, err := c.List(ctx, env.Actors.Anonymous, apiFamily, resource, nil)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusUnauthorized)
			}
		})
		s.Step("POST productOrder as ForeignLEAR for Seller1/Buyer1 -> 403", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, env.Actors.ForeignLEAR, apiFamily, resource, harness.ProductOrderPayload(initialDesc, offeringID, parties))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})

		s.RequireStep("POST productOrder as SellerLEAR -> 201", func(st *harness.Step) {
			resp, obj, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamily, resource, harness.ProductOrderPayload(initialDesc, offeringID, parties))
			if !st.NoError(err) || !st.Status(resp.StatusCode, http.StatusCreated) {
				st.Fail("body: %s", resp.String())
				return
			}
			id, _ := obj["id"].(string)
			st.NonEmpty("id", id)
			st.Equal("@type", obj["@type"], resource)
			st.Equal("description", obj["description"], initialDesc)
			targetID = id
		})

		s.Step("GET productOrder as Anonymous -> 403", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.Anonymous, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("GET productOrder as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.ForeignLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("LIST productOrder as ForeignLEAR excludes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, env.Actors.ForeignLEAR, apiFamily, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("foreign list must not include private productOrder", !harness.ContainsID(list, targetID))
			}
		})
		s.Step("GET productOrder as SellerLEAR -> 200", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("id", obj["id"], targetID)
			}
		})
		s.Step("GET productOrder as BuyerLEAR -> 200", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.BuyerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusOK)
			}
		})
		s.Step("LIST productOrder as BuyerLEAR includes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, env.Actors.BuyerLEAR, apiFamily, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("buyer list must include private productOrder", harness.ContainsID(list, targetID))
			}
		})
		s.Step("GET productOrder as ServerOperatorLEAR -> 200", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.ServerOperatorLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusOK)
			}
		})

		patch := harness.ProductOrderPayload(updatedDesc, offeringID, parties)
		delete(patch, "@type")
		s.Step("PATCH productOrder as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Patch(ctx, env.Actors.ForeignLEAR, apiFamily, resource, targetID, patch)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("PATCH productOrder as BuyerLEAR -> 200", func(st *harness.Step) {
			resp, obj, err := c.Patch(ctx, env.Actors.BuyerLEAR, apiFamily, resource, targetID, patch)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("description", obj["description"], updatedDesc)
			}
		})
		s.Step("GET productOrder confirms Buyer update persisted", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("description", obj["description"], updatedDesc)
			}
		})

		s.Step("DELETE productOrder as BuyerLEAR -> 403", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.BuyerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("DELETE productOrder as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.ForeignLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("DELETE productOrder as SellerLEAR -> 204", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNoContent)
			}
		})
		s.Step("GET deleted productOrder -> 404", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNotFound)
			}
		})
	})
}

func TestAgreement_CTK(t *testing.T) {
	harness.RunForModes(t, func(t *testing.T, env *harness.Env) {
		env.EnsureActorOrganizations(t)
		ctx := context.Background()
		c := env.Client
		s := harness.NewScenario(t, "TMF651 agreement CTK (private)", env.Mode)
		const (
			apiFamily = "agreementManagement"
			resource  = "agreement"
		)

		var offeringID string
		s.RequireStep("POST prerequisite productOffering -> 201", func(st *harness.Step) {
			offeringName := fmt.Sprintf("e2e-ctk-%s-agreement-offering", env.RunID)
			creator := env.Actors.SellerLEAR
			var sellerParties []map[string]any
			if env.Config.Features.OfferingLaunchOnlyByAdmin {
				creator = env.Actors.ServerOperatorLEAR
				sellerParties = env.RelatedPartySeller(t)
			}
			resp, obj, err := c.Create(ctx, creator, "productCatalogManagement", "productOffering", harness.ProductOfferingPayload(offeringName, "Launched", sellerParties))
			if !st.NoError(err) || !st.Status(resp.StatusCode, http.StatusCreated) {
				st.Fail("body: %s", resp.String())
				return
			}
			offeringID, _ = obj["id"].(string)
			st.NonEmpty("id", offeringID)
		})

		parties := env.RelatedPartySellerAndBuyer(t)
		initialName := fmt.Sprintf("e2e-ctk-%s-agreement-initial", env.RunID)
		updatedName := fmt.Sprintf("e2e-ctk-%s-agreement-updated", env.RunID)
		var targetID string

		engagedParty := env.EngagedPartySellerAndBuyer(t)
		s.Step("POST agreement as Anonymous -> 401", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, env.Actors.Anonymous, apiFamily, resource, harness.AgreementPayload(initialName, offeringID, engagedParty, parties))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusUnauthorized)
			}
		})
		s.Step("LIST agreement as Anonymous -> 401", func(st *harness.Step) {
			resp, _, err := c.List(ctx, env.Actors.Anonymous, apiFamily, resource, nil)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusUnauthorized)
			}
		})
		s.Step("POST agreement as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, env.Actors.ForeignLEAR, apiFamily, resource, harness.AgreementPayload(initialName, offeringID, engagedParty, parties))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})

		s.RequireStep("POST agreement as SellerLEAR -> 201", func(st *harness.Step) {
			resp, obj, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamily, resource, harness.AgreementPayload(initialName, offeringID, engagedParty, parties))
			if !st.NoError(err) || !st.Status(resp.StatusCode, http.StatusCreated) {
				st.Fail("body: %s", resp.String())
				return
			}
			id, _ := obj["id"].(string)
			st.NonEmpty("id", id)
			st.Equal("@type", obj["@type"], resource)
			st.Equal("name", obj["name"], initialName)
			targetID = id
		})

		s.Step("GET agreement as Anonymous -> 403", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.Anonymous, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("GET agreement as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.ForeignLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("LIST agreement as ForeignLEAR excludes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, env.Actors.ForeignLEAR, apiFamily, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("foreign list must not include private agreement", !harness.ContainsID(list, targetID))
			}
		})
		s.Step("GET agreement as SellerLEAR -> 200", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusOK)
			}
		})
		s.Step("GET agreement as BuyerLEAR -> 200", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.BuyerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusOK)
			}
		})
		s.Step("LIST agreement as BuyerLEAR includes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, env.Actors.BuyerLEAR, apiFamily, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("buyer list must include private agreement", harness.ContainsID(list, targetID))
			}
		})

		patch := harness.AgreementPayload(updatedName, offeringID, engagedParty, parties)
		delete(patch, "@type")
		s.Step("PATCH agreement as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Patch(ctx, env.Actors.ForeignLEAR, apiFamily, resource, targetID, patch)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("PATCH agreement as BuyerLEAR -> 200", func(st *harness.Step) {
			resp, obj, err := c.Patch(ctx, env.Actors.BuyerLEAR, apiFamily, resource, targetID, patch)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("name", obj["name"], updatedName)
			}
		})
		s.Step("GET agreement confirms Buyer update persisted", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("name", obj["name"], updatedName)
			}
		})

		s.Step("DELETE agreement as BuyerLEAR -> 403", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.BuyerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("DELETE agreement as SellerLEAR -> 204", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNoContent)
			}
		})
		s.Step("GET deleted agreement -> 404", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNotFound)
			}
		})
	})
}
