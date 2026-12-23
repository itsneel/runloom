# Sourced by bundled Keycloak setup with bash -e, authenticated kc() and the Studio client ID.
# Build off-line. An interrupted run leaves only unbound flows and can safely be retried.
configure_platform_mfa() {
  local bindings browser pattern prefix top forms first second enrolled condition
  bindings=$(kc get "clients/$studio" -r runloom --fields 'authenticationFlowBindingOverrides(browser)')
  pattern='"browser"[[:space:]]*:[[:space:]]*"([a-zA-Z0-9_-]+)"'
  if [[ "$bindings" =~ $pattern ]]; then
    browser=$(kc get "authentication/flows/${BASH_REMATCH[1]}" -r runloom --fields alias --format csv --noquotes)
    if [[ "$browser" =~ ^runloom-platform-v1-[a-zA-Z0-9-]+$ ]]; then
      local steps required
      steps=$(kc get "authentication/flows/$browser/executions" -r runloom --fields level,providerId,requirement --format csv --noquotes)
      required=$'2,conditional-level-of-authentication,REQUIRED\n2,auth-otp-form,REQUIRED'
      if [[ $'\n'"$steps"$'\n' == *$'\n'"$required"$'\n'* ]]; then return 0; fi
      echo "The managed Studio flow is missing its mandatory OTP challenge. Review it before upgrading." >&2
      return 1
    fi
    echo "Custom Studio browser flow. Configure platform MFA manually before upgrading." >&2
    return 1
  fi
  browser=$(kc get realms/runloom --fields browserFlow --format csv --noquotes)
  if [[ "$bindings" == *'"browser"'* || "$browser" != browser ]]; then
    echo "Custom browser flow. Configure platform MFA manually before upgrading." >&2
    return 1
  fi

  prefix="runloom-platform-v1-$RANDOM-$RANDOM"
  flow() {
    kc create authentication/flows -r runloom -i -s "alias=$prefix-$1" -s providerId=basic-flow -s "topLevel=$2" -s builtIn=false
  }
  step() {
    kc create authentication/executions -r runloom -i -s "parentFlow=$1" -s "requirement=$2" -s "authenticator=$3"
  }
  subflow() {
    kc create authentication/executions -r runloom -s "parentFlow=$1" -s "requirement=$2" -s authenticatorFlow=true -s "flowId=$3"
  }
  level() {
    condition=$(step "$1" REQUIRED conditional-level-of-authentication)
    kc create "authentication/executions/$condition/config" -r runloom -s "alias=$prefix-level-$2" \
      -s "config={\"loa-condition-level\":\"$2\",\"loa-max-age\":\"$3\"}"
  }
  top=$(flow browser true)
  forms=$(flow forms false)
  first=$(flow password false)
  second=$(flow mfa false)
  enrolled=$(flow enrolled false)
  step "$top" ALTERNATIVE auth-cookie
  step "$top" ALTERNATIVE identity-provider-redirector
  subflow "$top" ALTERNATIVE "$forms"
  subflow "$forms" CONDITIONAL "$first"
  level "$first" 1 36000
  step "$first" REQUIRED auth-username-password-form
  subflow "$forms" CONDITIONAL "$second"
  # Level two cannot be reused through SSO. A required OTP form enrolls new users.
  level "$second" 2 0
  step "$second" REQUIRED auth-otp-form

  # Keep the normal OTP challenge for enrolled users on ordinary Studio logins.
  # Do not ask twice if the step-up flow already validated their OTP.
  subflow "$forms" CONDITIONAL "$enrolled"
  step "$enrolled" REQUIRED conditional-user-configured
  condition=$(step "$enrolled" REQUIRED conditional-credential)
  kc create "authentication/executions/$condition/config" -r runloom -s "alias=$prefix-unused-otp" \
    -s 'config={"credentials":"otp","included":"false"}'
  step "$enrolled" REQUIRED auth-otp-form

  kc update "clients/$studio" -r runloom -s "authenticationFlowBindingOverrides.browser=$top"
}
configure_platform_mfa
