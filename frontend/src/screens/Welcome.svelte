<script lang="ts">
  import { app, toast, errText } from '../lib/state.svelte';
  import { api, refreshServers } from '../lib/events';
  import { Shield, Plus, Import } from 'lucide-svelte';

  async function importCfg() {
    try {
      const n = await api.ImportSSHConfig('');
      toast('ok', `Импортировано серверов: ${n}`);
      await refreshServers();
    } catch (e) {
      toast('error', errText(e));
    }
  }
</script>

<div class="welcome" style="--wails-draggable: drag">
  <div class="hero fade-in">
    <div class="icon"><Shield size={44} strokeWidth={1.6} /></div>
    <h1>Bastion Terminal</h1>
    <p class="lead">Подключение к серверам через Tor и прокси, статистика и защита сервера без риска потерять к нему доступ: каждое изменение сначала показывается как план, делается с резервной копией и само отменяется, если вы не подтвердите, что всё работает.</p>
    <div class="actions" style="--wails-draggable: no-drag">
      <button class="btn primary" onclick={() => (app.wizard = {})}><Plus size={16} /> Добавить сервер</button>
      <button class="btn" onclick={importCfg}><Import size={16} /> Импорт из ~/.ssh/config</button>
    </div>
    <div class="features">
      <div><b>Маршруты</b><span>напрямую, через Tor, SOCKS5- или HTTP-прокси, промежуточный сервер или их цепочку; имена серверов не утекают в ваш DNS</span></div>
      <div><b>Защита от самоблокировки</b><span>ключ проверяется до отключения паролей, порт SSH открывается до включения фаервола, сервер сам откатывает изменения по таймеру</span></div>
      <div><b>Оценка безопасности</b><span>28 проверок, что исправить первым, отчёты Markdown и JSON</span></div>
    </div>
  </div>
</div>

<style>
  .welcome {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 40px;
    background:
      radial-gradient(900px 500px at 70% -10%, var(--accent-bg), transparent 60%),
      radial-gradient(600px 400px at 10% 110%, var(--violet-bg), transparent 60%);
  }
  .hero {
    max-width: 640px;
    text-align: center;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 14px;
  }
  .icon {
    color: var(--accent);
    width: 84px;
    height: 84px;
    border-radius: 24px;
    display: grid;
    place-items: center;
    background: var(--accent-bg);
    box-shadow: 0 0 0 1px var(--border-strong) inset;
  }
  h1 {
    font-size: 30px;
    letter-spacing: -0.02em;
  }
  .lead {
    color: var(--text-2);
    font-size: 15px;
    line-height: 1.5;
    max-width: 540px;
  }
  .actions {
    display: flex;
    gap: 10px;
    margin-top: 8px;
  }
  .features {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 12px;
    margin-top: 28px;
    text-align: left;
  }
  .features div {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 14px;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--bg-1);
    font-size: 12.5px;
    color: var(--text-3);
  }
  .features b {
    color: var(--text);
  }
</style>
