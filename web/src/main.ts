import { createPinia } from 'pinia';
import { createApp } from 'vue';
import './style.css';
import App from './App.vue';
import { createGuardApi } from './api/guardApi';
import { createEventStreamClient } from './api/sseClient';
import { createFrontendLogger } from './logging/logger';
import { createConsoleSink } from './logging/sinks/consoleSink';
import { setStoreDependencies } from './stores/registry';
import { useLogStore } from './stores/useLogStore';
import { useVaultStore } from './stores/useVaultStore';

const isDevEnv = (import.meta as ImportMeta & { env?: { DEV?: boolean } }).env?.DEV === true;

const logger = createFrontendLogger();
if (isDevEnv) {
  logger.addSink(createConsoleSink());
}

const pinia = createPinia();
const getVaultId = (): string | null => useVaultStore(pinia).activeVaultId;

const api = createGuardApi({ logger, getVaultId });
const events = createEventStreamClient({ getVaultId });

setStoreDependencies({
  api,
  events,
  logger,
});

const app = createApp(App);
app.use(pinia);
useLogStore(pinia).attachToLogger(logger);
app.mount('#app');
