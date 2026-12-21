package special_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/DOME-Marketplace/tmfgo/e2etests/harness"
)

func TestCategory_CTK(t *testing.T) {
	harness.RunForModes(t, func(t *testing.T, env *harness.Env) {
		env.EnsureActorOrganizations(t)
		ctx := context.Background()
		c := env.Client
		s := harness.NewScenario(t, "TMF620 category CTK (special public)", env.Mode)
		const (
			apiFamily = "productCatalogManagement"
			resource  = "category"
		)

		initialName := fmt.Sprintf("e2e-ctk-%s-cat-initial", env.RunID)
		updatedName := fmt.Sprintf("e2e-ctk-%s-cat-updated", env.RunID)
		var targetID string

		s.Step("POST category as Anonymous -> 401", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, harness.Actors.Anonymous, apiFamily, resource, harness.CategoryPayload(initialName))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusUnauthorized)
			}
		})
		s.Step("POST category as SellerLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, harness.Actors.SellerLEAR, apiFamily, resource, harness.CategoryPayload(initialName))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("POST category as ServerOperatorNoPowers -> 403", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, harness.Actors.ServerOperatorNoPowers, apiFamily, resource, harness.CategoryPayload(initialName))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})

		s.RequireStep("POST category as ServerOperatorLEAR -> 201", func(st *harness.Step) {
			resp, obj, err := c.Create(ctx, harness.Actors.ServerOperatorLEAR, apiFamily, resource, harness.CategoryPayload(initialName))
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

		s.Step("GET category as Anonymous -> 200", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, harness.Actors.Anonymous, apiFamily, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("id", obj["id"], targetID)
			}
		})
		s.Step("LIST category as Anonymous includes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, harness.Actors.Anonymous, apiFamily, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("anonymous list must include category", harness.ContainsID(list, targetID))
			}
		})
		s.Step("GET category as ForeignLEAR -> 200", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, harness.Actors.ForeignLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusOK)
			}
		})

		patch := map[string]any{"name": updatedName}
		s.Step("PATCH category as SellerLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Patch(ctx, harness.Actors.SellerLEAR, apiFamily, resource, targetID, patch)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("PATCH category as ServerOperatorLEAR -> 200", func(st *harness.Step) {
			resp, obj, err := c.Patch(ctx, harness.Actors.ServerOperatorLEAR, apiFamily, resource, targetID, patch)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("name", obj["name"], updatedName)
			}
		})
		s.Step("GET category confirms update persisted", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, harness.Actors.Anonymous, apiFamily, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("name", obj["name"], updatedName)
			}
		})

		s.Step("DELETE category as SellerLEAR -> 403", func(st *harness.Step) {
			resp, err := c.Delete(ctx, harness.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("DELETE category as ServerOperatorLEAR -> 204", func(st *harness.Step) {
			resp, err := c.Delete(ctx, harness.Actors.ServerOperatorLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNoContent)
			}
		})
		s.Step("GET deleted category -> 404", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, harness.Actors.Anonymous, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNotFound)
			}
		})
	})
}

func TestOrganization_CTK(t *testing.T) {
	harness.RunForModes(t, func(t *testing.T, env *harness.Env) {
		ctx := context.Background()
		c := env.Client
		s := harness.NewScenario(t, "TMF632 organization CTK (special public)", env.Mode)
		const (
			apiFamily = "party"
			resource  = "organization"
		)

		elsiID := fmt.Sprintf("VATES-E2ECTK-%s", env.RunID)
		initialName := fmt.Sprintf("E2E CTK Org %s", env.RunID)
		updatedName := fmt.Sprintf("E2E CTK Org %s Updated", env.RunID)
		var targetID string

		s.Step("POST organization as SellerLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, harness.Actors.SellerLEAR, apiFamily, resource, harness.OrganizationPayload(initialName, elsiID))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("POST organization as ServerOperatorNoPowers -> 403", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, harness.Actors.ServerOperatorNoPowers, apiFamily, resource, harness.OrganizationPayload(initialName, elsiID))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})

		s.RequireStep("POST organization as ServerOperatorLEAR -> 201", func(st *harness.Step) {
			resp, obj, err := c.Create(ctx, harness.Actors.ServerOperatorLEAR, apiFamily, resource, harness.OrganizationPayload(initialName, elsiID))
			if !st.NoError(err) || !st.Status(resp.StatusCode, http.StatusCreated) {
				st.Fail("body: %s", resp.String())
				return
			}
			id, _ := obj["id"].(string)
			st.NonEmpty("id", id)
			st.Equal("@type", obj["@type"], resource)
			st.Equal("tradingName", obj["tradingName"], initialName)
			targetID = id
		})

		s.Step("GET organization as Anonymous -> 200", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, harness.Actors.Anonymous, apiFamily, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("id", obj["id"], targetID)
			}
		})
		s.Step("GET organization as ForeignLEAR -> 200", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, harness.Actors.ForeignLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusOK)
			}
		})

		patch := map[string]any{"tradingName": updatedName}
		s.Step("PATCH organization as SellerLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Patch(ctx, harness.Actors.SellerLEAR, apiFamily, resource, targetID, patch)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("PATCH organization as ServerOperatorLEAR -> 200", func(st *harness.Step) {
			resp, obj, err := c.Patch(ctx, harness.Actors.ServerOperatorLEAR, apiFamily, resource, targetID, patch)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("tradingName", obj["tradingName"], updatedName)
			}
		})
		s.Step("GET organization confirms update persisted", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, harness.Actors.Anonymous, apiFamily, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("tradingName", obj["tradingName"], updatedName)
			}
		})

		s.Step("DELETE organization as SellerLEAR -> 403", func(st *harness.Step) {
			resp, err := c.Delete(ctx, harness.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("DELETE organization as ServerOperatorLEAR -> 204", func(st *harness.Step) {
			resp, err := c.Delete(ctx, harness.Actors.ServerOperatorLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNoContent)
			}
		})
		s.Step("GET deleted organization -> 404", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, harness.Actors.Anonymous, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNotFound)
			}
		})
	})
}

func TestIndividual_CTK(t *testing.T) {
	harness.RunForModes(t, func(t *testing.T, env *harness.Env) {
		ctx := context.Background()
		c := env.Client
		s := harness.NewScenario(t, "TMF632 individual CTK (special private)", env.Mode)
		const (
			apiFamily = "party"
			resource  = "individual"
		)

		givenName := "E2E-" + env.RunID
		initialFamily := "Initial"
		updatedFamily := "Updated"
		var targetID string

		s.Step("POST individual as ForeignLEAR for Seller1 -> 403", func(st *harness.Step) {
			resp, _, err := c.Create(ctx, harness.Actors.ForeignLEAR, apiFamily, resource, harness.IndividualPayload(givenName, initialFamily, harness.SellerOrgID))
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})

		s.RequireStep("POST individual as SellerLEAR -> 201", func(st *harness.Step) {
			resp, obj, err := c.Create(ctx, harness.Actors.SellerLEAR, apiFamily, resource, harness.IndividualPayload(givenName, initialFamily, harness.SellerOrgID))
			if !st.NoError(err) || !st.Status(resp.StatusCode, http.StatusCreated) {
				st.Fail("body: %s", resp.String())
				return
			}
			id, _ := obj["id"].(string)
			st.NonEmpty("id", id)
			st.Equal("@type", obj["@type"], resource)
			st.Equal("givenName", obj["givenName"], givenName)
			st.Equal("familyName", obj["familyName"], initialFamily)
			targetID = id
		})

		s.Step("LIST individual as Anonymous -> 401", func(st *harness.Step) {
			resp, _, err := c.List(ctx, harness.Actors.Anonymous, apiFamily, resource, nil)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusUnauthorized)
			}
		})
		s.Step("GET individual as Anonymous -> 403", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, harness.Actors.Anonymous, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("GET individual as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, harness.Actors.ForeignLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("LIST individual as ForeignLEAR excludes ID", func(st *harness.Step) {
			resp, list, err := c.List(ctx, harness.Actors.ForeignLEAR, apiFamily, resource, url.Values{"limit": {"100"}})
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.True("foreign list must not include private individual", !harness.ContainsID(list, targetID))
			}
		})
		s.Step("GET individual as SellerLEAR -> 200", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, harness.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("id", obj["id"], targetID)
			}
		})
		s.Step("GET individual as ServerOperatorLEAR -> 200", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, harness.Actors.ServerOperatorLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusOK)
			}
		})

		patch := map[string]any{"familyName": updatedFamily}
		s.Step("PATCH individual as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, _, err := c.Patch(ctx, harness.Actors.ForeignLEAR, apiFamily, resource, targetID, patch)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("PATCH individual as SellerLEAR -> 200", func(st *harness.Step) {
			resp, obj, err := c.Patch(ctx, harness.Actors.SellerLEAR, apiFamily, resource, targetID, patch)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("familyName", obj["familyName"], updatedFamily)
			}
		})
		s.Step("GET individual confirms update persisted", func(st *harness.Step) {
			resp, obj, err := c.Get(ctx, harness.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) && st.Status(resp.StatusCode, http.StatusOK) {
				st.Equal("familyName", obj["familyName"], updatedFamily)
			}
		})

		s.Step("DELETE individual as ForeignLEAR -> 403", func(st *harness.Step) {
			resp, err := c.Delete(ctx, harness.Actors.ForeignLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusForbidden)
			}
		})
		s.Step("DELETE individual as SellerLEAR -> 204", func(st *harness.Step) {
			resp, err := c.Delete(ctx, harness.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNoContent)
			}
		})
		s.Step("GET deleted individual -> 404", func(st *harness.Step) {
			resp, _, err := c.Get(ctx, harness.Actors.SellerLEAR, apiFamily, resource, targetID)
			if st.NoError(err) {
				st.Status(resp.StatusCode, http.StatusNotFound)
			}
		})
	})
}
