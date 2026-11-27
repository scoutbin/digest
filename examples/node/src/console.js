const print = (write) => (msg, fields) =>
  fields ? write(msg, fields) : write(msg);

export const log = {
  trace: print(console.debug),
  debug: print(console.debug),
  info: print(console.info),
  warn: print(console.warn),
  error: (msg, { err }) => console.error(msg, err),
  fatal: print(console.error),
  request: ({ method, url, status }) =>
    console.log(`${method} ${url} ${status}`),
};
