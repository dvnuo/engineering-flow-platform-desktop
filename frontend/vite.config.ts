import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  build: { outDir: 'dist', emptyOutDir: true, target: 'chrome110', chunkSizeWarningLimit: 1200 },
  // The mock reads Spark's helper for apps from the Go side's folder.
  server: { port: 5199, strictPort: true, fs: { allow: ['..'] } },
});
