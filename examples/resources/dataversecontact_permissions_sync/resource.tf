# Publishes the scope's baseline permissions (its defaults.json).
# Every scope needs exactly one of these: with no published defaults every
# route answers "403 Missing required permission" — including reads.
resource "dataversecontact_permissions_sync" "default" {
  scope = "default"

  # Baseline permissions granted to every authenticated contact, keyed by
  # route name. Tokens: "me" / "team" / "all" read tiers, plus "write",
  # "write:all" and "create".
  default_permissions = {
    case    = ["me", "write", "create"]
    contact = ["me"]
  }

  # Let signed-in callers without a Dataverse contact self-register
  # (defaults to false).
  allow_self_register = true

  # Re-publish whenever any table definition changes. With real table
  # resources in the same config, hash their ids and add depends_on:
  #
  #   triggers = {
  #     tables_hash = sha256(join(",", [
  #       dataversecontact_table.case.id,
  #       dataversecontact_table.contact.id,
  #     ]))
  #   }
  #   depends_on = [
  #     dataversecontact_table.case,
  #     dataversecontact_table.contact,
  #   ]
  triggers = {
    tables_hash = "manual-1"
  }

  # For scopes where one signed-in person acts for several companies:
  #
  #   company_model = {
  #     strategy = "associated-accounts"
  #     associated_accounts = {
  #       relationship = "new_contact_account_assoc"
  #     }
  #   }
  #
  # For scopes where callers may self-join a company by email domain:
  #
  #   join = {
  #     strategy     = "domain-list"
  #     domain_field = "new_portaldomains"
  #   }
  #
  # For scopes whose contacts keep the address people sign in with somewhere
  # else (omit to use the API's default: CONTACT_EMAIL_COLUMN, else
  # emailaddress1):
  #
  #   contact_email_column = "emailaddress2"
  #
  # For scopes where only some contacts may sign in (a contact that fails these
  # gets a 403 "not set up for online access"; omit to let every active contact
  # with the email in):
  #
  #   contact_filters = ["cpa_portaluser eq true"]
  #
  # For scopes that send invites: the portal page an invite link opens, and the
  # page an invite batch's link opens (several asks behind one link). They can
  # be the same page, told apart by the fragment's key:
  #
  #   invite_url       = "https://portal.example.gov.uk/invite#token={token}"
  #   invite_batch_url = "https://portal.example.gov.uk/invite#batch={token}"
  #
  # To write to Dataverse when people sign in (portal events): mark a contact
  # as a portal user the first time, and keep one row per person with their
  # External ID, updated on each visit. The tables and columns are yours, in
  # your own solution; the API checks them before saving.
  #
  #   events_json = jsonencode({
  #     firstSignIn = {
  #       setColumns = { new_portaluser = true, new_portalfirstsignin = "{now}" }
  #     }
  #     visit = {
  #       atMostEvery = "8h"
  #       upsertRow = {
  #         table    = "new_portalidentity"
  #         key      = ["new_externalid", "new_contact"]
  #         columns  = {
  #           new_externalid = "{externalId}"
  #           new_contact    = "{contact}"
  #           new_lastseen   = "{now}"
  #           # A reference row named by its alternate key (Contact API 2.11.0+),
  #           # so the same config works in every environment:
  #           new_issuingsystem = { key = { new_name = "Entra External ID" } }
  #         }
  #         onCreate = { new_firstseen = "{now}" }
  #       }
  #     }
  #   })
}

output "permission_count" {
  value = dataversecontact_permissions_sync.default.permission_count
}
