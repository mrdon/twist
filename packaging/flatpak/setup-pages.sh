#!/usr/bin/env bash
# One-time setup so the release workflow can publish the signed flatpak repo
# to GitHub Pages. Safe to re-run.
#
# Reads the signing key from $GNUPGHOME (default ~/.gnupg). To use a separate
# keyring that holds the key:
#   GNUPGHOME=/path/to/keyring packaging/flatpak/setup-pages.sh
set -euo pipefail

REPO=mrdon/twist
KEY_ID=9C5F63B1AED331DC4278150B338B289722E6D150 # must match release.yml and repo-key.gpg
KEYRING=${GNUPGHOME:-$HOME/.gnupg}

if ! GNUPGHOME=$KEYRING gpg --list-secret-keys "$KEY_ID" >/dev/null 2>&1; then
  echo "Signing key $KEY_ID not found in $KEYRING; set GNUPGHOME to the keyring that has it." >&2
  exit 1
fi

echo "==> Storing the private signing key as the FLATPAK_GPG_PRIVATE_KEY secret"
GNUPGHOME=$KEYRING gpg --armor --export-secret-keys "$KEY_ID" |
  gh secret set FLATPAK_GPG_PRIVATE_KEY -R "$REPO"

echo "==> Enabling GitHub Pages (deployed from Actions)"
if gh api "repos/$REPO/pages" >/dev/null 2>&1; then
  gh api -X PUT "repos/$REPO/pages" -f build_type=workflow >/dev/null
  echo "    already enabled; set to deploy from Actions"
else
  gh api -X POST "repos/$REPO/pages" -f build_type=workflow >/dev/null
fi

echo "==> Allowing v* tags and main to deploy to the github-pages environment"
gh api -X PUT "repos/$REPO/environments/github-pages" --input - >/dev/null <<'EOF'
{"deployment_branch_policy":{"protected_branches":false,"custom_branch_policies":true}}
EOF
existing=$(gh api "repos/$REPO/environments/github-pages/deployment-branch-policies" \
  -q '.branch_policies[] | "\(.type):\(.name)"')
for policy in "tag:v*" "branch:main"; do
  if grep -qxF "$policy" <<<"$existing"; then
    echo "    $policy already allowed"
  else
    gh api -X POST "repos/$REPO/environments/github-pages/deployment-branch-policies" \
      -f type="${policy%%:*}" -f name="${policy#*:}" >/dev/null
    echo "    allowed $policy"
  fi
done

if [[ $KEYRING != "$HOME/.gnupg" ]]; then
  echo
  read -r -p "Back up the signing key into your own gpg keyring (~/.gnupg)? [y/N] " answer
  if [[ $answer =~ ^[Yy] ]]; then
    GNUPGHOME=$KEYRING gpg --export-secret-keys "$KEY_ID" | GNUPGHOME=$HOME/.gnupg gpg --import
  fi
fi

echo
echo "Done. Secrets:"
gh secret list -R "$REPO"
echo "Pages: $(gh api "repos/$REPO/pages" -q .html_url)"
