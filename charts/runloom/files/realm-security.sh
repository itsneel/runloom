# Hosted bundled realms only. Never replace a whole realm representation.
limits=$(kc get realms/runloom --fields accessTokenLifespan,ssoSessionIdleTimeout,ssoSessionMaxLifespan,failureFactor,eventsExpiration)
bounded() {
  local pattern="\"$1\"[[:space:]]*:[[:space:]]*([0-9]+)" value=$2
  if [[ "$limits" =~ $pattern ]] && (( BASH_REMATCH[1] > 0 && BASH_REMATCH[1] < value )); then
    value=${BASH_REMATCH[1]}
  fi
  printf '%s=%s' "$1" "$value"
}

policy=$(kc get realms/runloom --fields passwordPolicy --format csv --noquotes)
# Keep custom requirements, including longer histories and longer passwords.
minimum() {
  local pattern="(^| and )$1\\(([0-9]+)\\)($| and )"
  if [[ "$policy" =~ $pattern ]]; then
    if (( BASH_REMATCH[2] < $2 )); then
      policy=${policy/"${BASH_REMATCH[0]}"/"${BASH_REMATCH[1]}$1($2)${BASH_REMATCH[3]}"}
    fi
  else
    policy="${policy:+$policy and }$1($2)"
  fi
}
minimum length 15
minimum passwordHistory 5
for rule in notUsername notEmail; do
  if [[ " $policy " != *" $rule("* ]]; then policy+=" and $rule(undefined)"; fi
done
kc update realms/runloom -n -s "passwordPolicy=$policy" \
  -s verifyEmail=true -s rememberMe=false -s bruteForceProtected=true \
  -s revokeRefreshToken=true -s refreshTokenMaxReuse=0 \
  -s eventsEnabled=true -s adminEventsEnabled=true -s adminEventsDetailsEnabled=false \
  -s "$(bounded eventsExpiration 2592000)" -s "$(bounded failureFactor 5)" \
  -s "$(bounded accessTokenLifespan 300)" -s "$(bounded ssoSessionIdleTimeout 1800)" \
  -s "$(bounded ssoSessionMaxLifespan 28800)"
