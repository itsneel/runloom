(() => {
  const params = new URLSearchParams(location.search);
  history.replaceState(null, '', location.pathname);
  const state = params.get('state');
  if (!state || !/^[\w-]{43}$/.test(state)) return;
  const channel = new BroadcastChannel('runloom-oauth-' + state);
  channel.postMessage({ state, code: params.get('error') ? null : params.get('code') });
  channel.close();
  window.close();
})();
