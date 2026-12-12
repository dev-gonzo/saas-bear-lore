const net = require('node:net');

// Dedicated non-conventional port range (54640-54649) to avoid collisions
// with standard installations (5432, 8000, 8080, 8082, 8083, 11434, 4200, 6379).
const PREFERRED_PORTS = {
  postgres: 54640,
  coreApi: 54641,
  bff: 54642,
  aiEngine: 54643,
  ollama: 54644,
  languageTool: 54645
};

function tryBindPort(port, host = '127.0.0.1') {
  return new Promise((resolve) => {
    const server = net.createServer();
    server.unref();

    server.once('error', () => {
      resolve(null);
    });

    server.listen(port, host, () => {
      const address = server.address();
      const boundPort = address && typeof address === 'object' ? address.port : null;
      server.close(() => resolve(boundPort));
    });
  });
}

async function allocatePort(preferredPort, host = '127.0.0.1') {
  if (Number.isInteger(preferredPort) && preferredPort > 0) {
    const preferred = await tryBindPort(preferredPort, host);
    if (preferred !== null) {
      return preferred;
    }
  }

  const dynamicPort = await tryBindPort(0, host);
  if (dynamicPort === null) {
    throw new Error(`Failed to allocate a free TCP port on ${host}`);
  }
  return dynamicPort;
}

module.exports = {
  PREFERRED_PORTS,
  allocatePort
};
