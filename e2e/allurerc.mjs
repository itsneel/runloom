export default {
  name: 'Runloom E2E',
  historyPath: process.env.E2E_STATE + '/history.jsonl',
  plugins: { awesome: { options: { singleFile: true } } },
};
