import '@fontsource-variable/inter';
import '@fontsource-variable/jetbrains-mono';
import '@xterm/xterm/css/xterm.css';
import './style.css';
import { mount } from 'svelte';
import App from './App.svelte';
import { bootstrap } from './lib/events';

const app = mount(App, { target: document.getElementById('app')! });
bootstrap();

export default app;
