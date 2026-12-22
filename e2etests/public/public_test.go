package public_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/DOME-Marketplace/tmfgo/e2etests/harness"
)

const apiFamilyCatalog = "productCatalogManagement"

func TestProductOffering_CTK(t *testing.T) {
	harness.RunForModes(t, func(t *testing.T, env *harness.Env) {
		env.EnsureActorOrganizations(t)
		ctx := context.Background()
		c := env.Client
		s := harness.NewScenario(t, "TMF620 productOffering CTK", env.Mode)
		const resource = "productOffering"

		initialName := fmt.Sprintf("e2e-ctk-%s-offering-initial", env.RunID)
		updatedName := fmt.Sprintf("e2e-ctk-%s-offering-launched", env.RunID)
		var targetID string

		// Negative authorization checks on CREATE
		s.Step("POST productOffering as Anonymous -> 401", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, harness.ProductOfferingPayload(initialName, "In Design", nil))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusUnauthorized)
			}
		})
		s.Step("POST productOffering with TamperedSeller token -> 400", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, env.Actors.TamperedSeller, apiFamilyCatalog, resource, harness.ProductOfferingPayload(initialName, "In Design", nil))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusBadRequest)
			}
		})
		s.Step("POST productOffering as SellerNoPowers -> 403", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, env.Actors.SellerNoPowers, apiFamilyCatalog, resource, harness.ProductOfferingPayload(initialName, "In Design", nil))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("POST productOffering as ForeignLEAR claiming Seller1 -> 403", func(st *harness.Step) {
			payload := harness.ProductOfferingPayload(initialName, "In Design", env.RelatedPartySeller(t))
			resp, _, err := c.Create(ctx, env.Actors.ForeignLEAR, apiFamilyCatalog, resource, payload)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})

		// Create without relatedParty to verify auto-populated Seller/SellerOperator
		s.RequireStep("POST productOffering as SellerLEAR (In Design) -> 201", func(st *harness.Step) {
			resp, obj, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, harness.ProductOfferingPayload(initialName, "In Design", nil))
			if !st.NoError(err) || !st.Status(resp.StatusCode, http.StatusCreated) {
				st.Fail("body: %s", resp.String())
				return
			}
			id, _ := obj["id"].(string)
			href, _ := obj["href"].(string)
			st.NonEmpty("id", id)
			st.NonEmpty("href", href)
			st.Equal("@type", obj["@type"], resource)
			st.Equal("name", obj["name"], initialName)
			st.Equal("lifecycleStatus", obj["lifecycleStatus"], "In Design")
			targetID = id
		})

		// Visibility BEFORE Launched
		s.Step("GET unlaunched productOffering as Anonymous -> 403", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("LIST unlaunched productOffering as Anonymous excludes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("anonymous list must not include unlaunched offering", !harness.ContainsID(list, targetID))
			}
		})
		s.Step("GET unlaunched productOffering as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.ForeignLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("LIST unlaunched productOffering as ForeignLEAR excludes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, env.Actors.ForeignLEAR, apiFamilyCatalog, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("foreign list must not include unlaunched offering", !harness.ContainsID(list, targetID))
			}
		})
		s.Step("GET unlaunched productOffering as SellerLEAR -> 200", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("id", obj["id"], targetID)
				st.Equal("name", obj["name"], initialName)
				st.Equal("lifecycleStatus", obj["lifecycleStatus"], "In Design")
			}
		})
		s.Step("LIST unlaunched productOffering as SellerLEAR includes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("seller list must include unlaunched offering", harness.ContainsID(list, targetID))
			}
		})
		s.Step("GET unlaunched productOffering as ServerOperatorLEAR -> 200", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.ServerOperatorLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusOK)
			}
		})

		// Update authorization checks + Launch
		patch := map[string]any{
			"name":            updatedName,
			"lifecycleStatus": "Launched",
		}
		s.Step("PATCH productOffering as Anonymous -> 401", func(st *harness.Step) {
			resp, _, err := c.Patch(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, targetID, patch)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusUnauthorized)
			}
		})
		s.Step("PATCH productOffering as SellerCreateOnly -> 403", func(st *harness.Step) {
			resp, _, err := c.Patch(ctx, env.Actors.SellerCreateOnly, apiFamilyCatalog, resource, targetID, patch)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("PATCH productOffering as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Patch(ctx, env.Actors.ForeignLEAR, apiFamilyCatalog, resource, targetID, patch)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		if env.Config.Features.OfferingLaunchOnlyByAdmin {
			s.Step("PATCH productOffering as SellerLEAR to Launched -> 403", func(st *harness.Step) {
				resp, _, err := c.Patch(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID, patch)
				if st.NoError(err) {
					st.Status(resp.StatusCode, http.StatusForbidden)
				}
			})
			s.RequireStep("PATCH productOffering as ServerOperatorLEAR to Launched -> 200", func(st *harness.Step) {
				resp, obj, err := c.Patch(ctx, env.Actors.ServerOperatorLEAR, apiFamilyCatalog, resource, targetID, patch)
				if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
					st.Equal("id", obj["id"], targetID)
					st.Equal("name", obj["name"], updatedName)
					st.Equal("lifecycleStatus", obj["lifecycleStatus"], "Launched")
				}
			})
		} else {
			s.Step("PATCH productOffering as SellerLEAR to Launched -> 200", func(st *harness.Step) {
				resp, obj, err := c.Patch(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID, patch)
				if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
					st.Equal("id", obj["id"], targetID)
					st.Equal("name", obj["name"], updatedName)
					st.Equal("lifecycleStatus", obj["lifecycleStatus"], "Launched")
				}
			})
		}

		// Visibility AFTER Launch
		s.Step("GET launched productOffering as Anonymous -> 200", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("name", obj["name"], updatedName)
				st.Equal("lifecycleStatus", obj["lifecycleStatus"], "Launched")
			}
		})
		s.Step("LIST launched productOffering as Anonymous includes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("anonymous list must include launched offering", harness.ContainsID(list, targetID))
			}
		})
		s.Step("GET launched productOffering as ForeignLEAR with fields filter -> 200", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, env.Actors.ForeignLEAR, apiFamilyCatalog, resource, targetID, url.Values{"fields": {"name,lifecycleStatus"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("id", obj["id"], targetID)
				st.Equal("name", obj["name"], updatedName)
				st.Equal("lifecycleStatus", obj["lifecycleStatus"], "Launched")
			}
		})

		// Delete authorization checks + verification
		s.Step("DELETE productOffering as Anonymous -> 401", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusUnauthorized)
			}
		})
		s.Step("DELETE productOffering as SellerCreateOnly -> 403", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.SellerCreateOnly, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("DELETE productOffering as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.ForeignLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("DELETE productOffering as SellerLEAR -> 204", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusNoContent) {
				st.True("DELETE response body must be empty", len(resp.Body) == 0)
			}
		})
		s.Step("GET deleted productOffering as SellerLEAR -> 404", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNotFound)
			}
		})
	})
}

func TestProductSpecification_CTK(t *testing.T) {
	harness.RunForModes(t, func(t *testing.T, env *harness.Env) {
		env.EnsureActorOrganizations(t)
		ctx := context.Background()
		c := env.Client
		s := harness.NewScenario(t, "TMF620 productSpecification CTK", env.Mode)
		const resource = "productSpecification"

		initialName := fmt.Sprintf("e2e-ctk-%s-spec-initial", env.RunID)
		updatedName := fmt.Sprintf("e2e-ctk-%s-spec-launched", env.RunID)
		var targetID string

		s.Step("POST productSpecification as Anonymous -> 401", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, harness.ProductSpecificationPayload(initialName, "In Study", nil))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusUnauthorized)
			}
		})
		s.Step("POST productSpecification as SellerNoPowers -> 403", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, env.Actors.SellerNoPowers, apiFamilyCatalog, resource, harness.ProductSpecificationPayload(initialName, "In Study", nil))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.RequireStep("POST productSpecification as SellerLEAR (In Study) -> 201", func(st *harness.Step) {
			resp, obj, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, harness.ProductSpecificationPayload(initialName, "In Study", nil))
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

		s.Step("GET unlaunched productSpecification as Anonymous -> 403", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("GET unlaunched productSpecification as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.ForeignLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("GET unlaunched productSpecification as SellerLEAR -> 200", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("id", obj["id"], targetID)
			}
		})

		patch := map[string]any{
			"name":            updatedName,
			"lifecycleStatus": "Launched",
		}
		s.Step("PATCH productSpecification as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Patch(ctx, env.Actors.ForeignLEAR, apiFamilyCatalog, resource, targetID, patch)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("PATCH productSpecification as SellerLEAR to Launched -> 200", func(st *harness.Step) {
			resp, obj, err := c.Patch(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID, patch)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("name", obj["name"], updatedName)
				st.Equal("lifecycleStatus", obj["lifecycleStatus"], "Launched")
			}
		})

		s.Step("GET launched productSpecification as Anonymous -> 200", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("name", obj["name"], updatedName)
			}
		})
		s.Step("LIST launched productSpecification as Anonymous includes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("anonymous list must include launched spec", harness.ContainsID(list, targetID))
			}
		})

		s.Step("DELETE productSpecification as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.ForeignLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("DELETE productSpecification as SellerLEAR -> 204", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNoContent)
			}
		})
		s.Step("GET deleted productSpecification -> 404", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNotFound)
			}
		})
	})
}

func TestProductOffering_NegotiatedPrivate_CTK(t *testing.T) {
	harness.RunForModes(t, func(t *testing.T, env *harness.Env) {
		env.EnsureActorOrganizations(t)
		ctx := context.Background()
		c := env.Client
		s := harness.NewScenario(t, "TMF620 negotiated private productOffering CTK", env.Mode)
		const resource = "productOffering"

		parties := env.RelatedPartySellerAndBuyer(t)
		initialName := fmt.Sprintf("e2e-ctk-%s-negotiated", env.RunID)
		updatedName := fmt.Sprintf("e2e-ctk-%s-negotiated-updated", env.RunID)
		var targetID string

		// Reject malformed relatedParty missing @referredType before forwarding or storing.
		s.Step("POST productOffering with relatedParty missing @referredType -> 400", func(st *harness.Step) {
			invalidParties := []map[string]any{
				{
					"id":   env.OrgResourceID(t, harness.SellerOrgID),
					"name": "did:elsi:" + harness.SellerOrgID,
					"role": "Seller",
				},
			}
			resp, _, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, harness.ProductOfferingPayload(initialName, "Launched", invalidParties))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusBadRequest)
			}
		})

		// Even though lifecycleStatus is "Launched", having Buyer/BuyerOperator makes it private.
		if env.Config.Features.OfferingLaunchOnlyByAdmin {
			s.Step("POST negotiated productOffering (Launched + Buyer) as SellerLEAR -> 403", func(st *harness.Step) {
				resp, _, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, harness.ProductOfferingPayload(initialName, "Launched", parties))
				if st.NoError(err) {
					st.Status(resp.StatusCode, http.StatusForbidden)
				}
			})
			s.RequireStep("POST negotiated productOffering (Launched + Buyer) as ServerOperatorLEAR -> 201", func(st *harness.Step) {
				resp, obj, err := c.Create(ctx, env.Actors.ServerOperatorLEAR, apiFamilyCatalog, resource, harness.ProductOfferingPayload(initialName, "Launched", parties))
				if !st.NoError(err) || !st.Status(resp.StatusCode, http.StatusCreated) {
					st.Fail("body: %s", resp.String())
					return
				}
				id, _ := obj["id"].(string)
				st.NonEmpty("id", id)
				targetID = id
			})
		} else {
			s.RequireStep("POST negotiated productOffering (Launched + Buyer) as SellerLEAR -> 201", func(st *harness.Step) {
				resp, obj, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, harness.ProductOfferingPayload(initialName, "Launched", parties))
				if !st.NoError(err) || !st.Status(resp.StatusCode, http.StatusCreated) {
					st.Fail("body: %s", resp.String())
					return
				}
				id, _ := obj["id"].(string)
				st.NonEmpty("id", id)
				targetID = id
			})
		}

		s.Step("GET negotiated offering as Anonymous -> 403", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("LIST negotiated offering as Anonymous excludes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, env.Actors.Anonymous, apiFamilyCatalog, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("anonymous list must not include negotiated private offering", !harness.ContainsID(list, targetID))
			}
		})
		s.Step("GET negotiated offering as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.ForeignLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("LIST negotiated offering as ForeignLEAR excludes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, env.Actors.ForeignLEAR, apiFamilyCatalog, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("foreign list must not include negotiated private offering", !harness.ContainsID(list, targetID))
			}
		})
		s.Step("GET negotiated offering as SellerLEAR -> 200", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusOK)
			}
		})
		s.Step("GET negotiated offering as BuyerLEAR -> 200", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.BuyerLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusOK)
			}
		})
		s.Step("GET negotiated offering as ServerOperatorLEAR -> 200", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.ServerOperatorLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusOK)
			}
		})

		patch := map[string]any{
			"name":         updatedName,
			"relatedParty": parties,
		}
		s.Step("PATCH negotiated offering as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Patch(ctx, env.Actors.ForeignLEAR, apiFamilyCatalog, resource, targetID, patch)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("PATCH negotiated offering as BuyerLEAR -> 200", func(st *harness.Step) {
			resp, obj, err := c.Patch(ctx, env.Actors.BuyerLEAR, apiFamilyCatalog, resource, targetID, patch)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("name", obj["name"], updatedName)
			}
		})
		s.Step("GET negotiated offering confirms Buyer update persisted", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("name", obj["name"], updatedName)
			}
		})

		// Buyer cannot delete private objects directly
		s.Step("DELETE negotiated offering as BuyerLEAR -> 403", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.BuyerLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("DELETE negotiated offering as SellerLEAR -> 204", func(st *harness.Step) {
			resp, err := c.Delete(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNoContent)
			}
		})
		s.Step("GET deleted negotiated offering -> 404", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNotFound)
			}
		})
	})
}

func TestHrefReferenceValidation_CTK(t *testing.T) {
	harness.RunForModes(t, func(t *testing.T, env *harness.Env) {
		env.EnsureActorOrganizations(t)
		ctx := context.Background()
		c := env.Client
		s := harness.NewScenario(t, "TMF620 nested href reference validation CTK", env.Mode)
		const resource = "productOffering"

		attachmentServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/terms.pdf":
				w.Header().Set("Content-Type", "application/pdf")
				w.WriteHeader(http.StatusOK)
				if r.Method != http.MethodHead {
					_, _ = w.Write([]byte("%PDF-1.4 dummy"))
				}
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer attachmentServer.Close()

		missingSpecID := "urn:ngsi-ld:product-specification:00000000-0000-0000-0000-000000000000"
		name := fmt.Sprintf("e2e-ctk-%s-href-check", env.RunID)

		s.Step("POST productOffering with non-existent productSpecification.href URN -> 400", func(st *harness.Step) {
			payload := harness.ProductOfferingPayload(name, "In Design", nil)
			payload["productSpecification"] = map[string]any{
				"id":   missingSpecID,
				"href": missingSpecID,
				"name": "Missing Spec",
			}
			resp, _, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, payload)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusBadRequest)
			}
		})

		s.Step("POST productOffering with unsupported relative href -> 400", func(st *harness.Step) {
			payload := harness.ProductOfferingPayload(name, "In Design", nil)
			payload["attachment"] = []map[string]any{
				{"name": "relative", "href": "/tmf-api/productCatalogManagement/v4/productSpecification/1"},
			}
			resp, _, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, payload)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusBadRequest)
			}
		})

		s.Step("POST productOffering with unsupported ftp href -> 400", func(st *harness.Step) {
			payload := harness.ProductOfferingPayload(name, "In Design", nil)
			payload["attachment"] = []map[string]any{
				{"name": "ftp", "href": "ftp://example.com/terms.pdf"},
			}
			resp, _, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, payload)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusBadRequest)
			}
		})

		s.Step("POST productOffering with attachment href returning 404 -> 400", func(st *harness.Step) {
			payload := harness.ProductOfferingPayload(name, "In Design", nil)
			payload["attachment"] = []map[string]any{
				{"name": "missing-pdf", "href": attachmentServer.URL + "/missing.pdf"},
			}
			resp, _, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, payload)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusBadRequest)
			}
		})

		if env.Mode == harness.ModeLocal {
			var specID string
			s.RequireStep("POST prerequisite productSpecification -> 201", func(st *harness.Step) {
				specName := fmt.Sprintf("e2e-ctk-%s-href-spec", env.RunID)
				resp, obj, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, "productSpecification", harness.ProductSpecificationPayload(specName, "In Study", nil))
				if !st.NoError(err) || !st.Status(resp.StatusCode, http.StatusCreated) {
					st.Fail("body: %s", resp.String())
					return
				}
				specID, _ = obj["id"].(string)
				st.NonEmpty("id", specID)
			})

			var offeringID string
			s.RequireStep("POST productOffering with reachable attachment URL href -> 201", func(st *harness.Step) {
				payload := harness.ProductOfferingPayload(name, "In Design", nil)
				payload["attachment"] = []map[string]any{
					{"name": "terms", "href": attachmentServer.URL + "/terms.pdf"},
				}
				resp, obj, err := c.Create(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, payload)
				if !st.NoError(err) || !st.Status(resp.StatusCode, http.StatusCreated) {
					st.Fail("body: %s", resp.String())
					return
				}
				offeringID, _ = obj["id"].(string)
				st.NonEmpty("id", offeringID)
			})

			s.Step("PATCH productOffering adding non-existent URN href -> 400", func(st *harness.Step) {
				patch := map[string]any{
					"productSpecification": map[string]any{
						"id":   missingSpecID,
						"href": missingSpecID,
					},
				}
				resp, _, err := c.Patch(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, offeringID, patch)
				if st.NoError(err) {
					st.Status(resp.StatusCode, http.StatusBadRequest)
				}
			})

			s.Step("PATCH productOffering adding existing productSpecification URN href -> 200", func(st *harness.Step) {
				patch := map[string]any{
					"productSpecification": map[string]any{
						"id":   specID,
						"href": specID,
					},
				}
				resp, _, err := c.Patch(ctx, env.Actors.SellerLEAR, apiFamilyCatalog, resource, offeringID, patch)
				if st.NoError(err) {
					st.Status(resp.StatusCode, http.StatusOK)
				}
			})
		}
	})
}
