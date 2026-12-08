const accents = {
  transform: 'light-dark(#009282, #52ffe4)',
  collection: 'light-dark(#4f910c, #bbf16c)',
  merge: 'light-dark(#008ac2, #66d7fc)',
  file: 'light-dark(#9b5313, #ffc690)',
  database: 'light-dark(#0c9251, #54ec9e)',
  activity: 'light-dark(#3761c2, #a0bafc)',
  integration: 'light-dark(#008da4, #46e7fd)',
  http: 'light-dark(#0267e9, #87beff)',
  email: 'light-dark(#d4279d, #ff94d0)',
  code: 'light-dark(#97710d, #fcd669)',
  subworkflow: 'light-dark(#6b2fce, #b99cf9)',
  llm: 'light-dark(#8548e1, #c4a4ff)',
  decision: 'light-dark(#da18ce, #fc8df3)',
  condition: 'light-dark(#c16900, #ffc277)',
  parallel: 'light-dark(#4156dc, #a9b3ff)',
  foreach: 'light-dark(#9a8005, #f6e36b)',
  repeat: 'light-dark(#dd5708, #ffaf7b)',
  wait: 'light-dark(#4876ac, #a3c1df)',
  callback: 'light-dark(#009369, #57f2b4)',
  signal: 'light-dark(#4f3cd4, #b2acff)',
  approval: 'light-dark(#b86f00, #ffcd69)',
  pause: 'light-dark(#af5534, #eeb093)',
  guard: 'light-dark(#d03650, #ffa0ae)',
  fail: 'light-dark(#ea1d10, #ffa092)',
  end: 'light-dark(#3a943a, #a3df9a)',
  manual: 'light-dark(#2a9446, #9be79e)',
  webhook: 'light-dark(#0084ad, #75e9ff)',
  child: 'light-dark(#773ead, #cfa4ee)',
  handler: 'light-dark(#5833af, #c4affd)',
  join: 'light-dark(#6d788e, #b4bdce)',
  finish: 'light-dark(#6d788e, #b4bdce)',
};

export function workflowNodeAccent(type?: string): string {
  return type && Object.hasOwn(accents, type)
    ? accents[type as keyof typeof accents]
    : 'var(--rl-muted)';
}
