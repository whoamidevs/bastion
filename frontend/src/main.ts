import '@fontsource-variable/inter';
import '@fontsource-variable/jetbrains-mono';
import '@xterm/xterm/css/xterm.css';
import './style.css';
import './motion.css';
import { mount } from 'svelte';
import App from './App.svelte';
import { bootstrap } from './lib/events';
import { os } from './lib/platform';

document.documentElement.dataset.os = os;

const app = mount(App, { target: document.getElementById('app')! });
bootstrap();

export default app;
