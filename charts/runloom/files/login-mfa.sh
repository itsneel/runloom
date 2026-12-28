# Only change the minimum browser level on the managed Studio client. Preserve
# previously enrolled authenticators, PKCE and unrelated client attributes.
configure_login_mfa() {
  local client
  client=$(kc get "clients/$studio" -r runloom)
  client=${client//[[:space:]]/}
  if [[ "$client" == *'"runloom.login.mfa":"true"'* ]]; then
    if [[ "$client" != *'"minimum.acr.value":"2"'* || "$client" != *'"acr.loa.map":"{\"2\":2}"'* ]]; then
      echo "Managed login MFA settings have changed. Check the Studio client before upgrading." >&2
      return 1
    fi
    if [[ "$1" == false ]]; then
      kc update "clients/$studio" -r runloom -s 'attributes."minimum.acr.value"=null' \
        -s 'attributes."acr.loa.map"=null' -s 'attributes."runloom.login.mfa"=null'
    fi
  elif [[ "$1" == true ]]; then
    if [[ "$client" == *'"minimum.acr.value"'* || "$client" == *'"acr.loa.map"'* ]]; then
      echo "Custom Studio ACR settings. Configure login MFA and manage the browser flow externally." >&2
      return 1
    fi
    kc update "clients/$studio" -r runloom -s 'attributes."acr.loa.map"="{\"2\":2}"' \
      -s 'attributes."minimum.acr.value"="2"' -s 'attributes."runloom.login.mfa"="true"'
  fi
}
