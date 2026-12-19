import {defineConfig} from 'vite';
import react from '@vitejs/plugin-react';

const host = '127.0.0.1';
const port = 5271;
const proxy = {'/api': {target: 'http://127.0.0.1:18872'}};
const endpoint = {host,port,strictPort:true,proxy};

export default defineConfig({
  plugins: [react(), {
    name: 'mpack-local-endpoint',
    configResolved(config) {
      if (config.command !== 'serve') return;
      for (const listen of [config.server,config.preview]) {
        if (listen.host !== host || listen.port !== port || !listen.strictPort) {
          throw new Error('mPackStation frontend requires 127.0.0.1:5271 with strictPort enabled.');
        }
      }
    },
  }],
  server: endpoint,
  preview: endpoint,
  build: {
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (!id.includes('/node_modules/')) return;
          if (/\/(react|react-dom|scheduler|react-router|react-router-dom)\//.test(id)) return 'react';
          if (id.includes('/zod/')) return 'schemas';
          if (id.includes('/lucide-react/')) return 'icons';
          if (id.includes('/antd/') || id.includes('/@ant-design/') || id.includes('/@rc-component/')) return 'controls';
        },
      },
    },
  },
});
