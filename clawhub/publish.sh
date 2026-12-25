#!/bin/sh
# Publish clawhub/colliedesk to ClawHub as @colliedesk/colliedesk.
# Run by hand, from the repository root, after `npx -y clawhub@0.27.0 login` with an account that may publish
# for the colliedesk owner. CI never runs this; it only checks the folder
# (.github/scripts/clawhub-skill-check.py). Every ClawHub skill is MIT-0.
set -eu
cd "$(dirname "$0")/.."
python3 -I .github/scripts/clawhub-skill-check.py clawhub/colliedesk
npx -y clawhub@0.27.0 skill publish clawhub/colliedesk --slug colliedesk \
  --name "Colliedesk Customer Support Inbox" --owner colliedesk \
  --categories productivity,communication,integrations \
  --topics helpdesk,customer-support,shared-inbox,mcp,freshdesk-alternative "$@"
