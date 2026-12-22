<script lang="ts">
  import Entities from './Entities.svelte';
  import { copyText } from '../../lib/coolify';
  import { Copy } from 'lucide-svelte';

  let { server, path, scope }: { server: string; path: string; scope: 'team' | 'project' | 'environment' | 'server' } = $props();
  const how = (key: string) => `{{${scope}.${key}}}`;
</script>

<Entities
  {server}
  {path}
  about={`Чтобы взять значение в приложении, впишите в его переменную ${how('ИМЯ')}.`}
  addLabel="переменная"
  empty="Общих переменных здесь нет."
  id={(e) => String(e.id ?? e.uuid)}
  name={(e) => e.key}
  sub={(e) => [how(e.key), e.comment].filter(Boolean).join(' · ')}
  fields={(e, v) => [
    {
      fields: [
        { key: 'key', label: 'Имя', required: true, placeholder: 'SMTP_HOST' },
        { key: 'value', label: 'Значение', type: v.is_multiline ? 'area' : 'secret', hint: e?.is_shown_once ? 'Coolify больше не показывает это значение. Новое заменит прежнее.' : undefined },
        { key: 'comment', label: 'Заметка' },
        { key: 'is_multiline', label: 'Несколько строк', type: 'bool' },
        { key: 'is_literal', label: 'Не подставлять $ПЕРЕМЕННЫЕ', type: 'bool' },
      ],
    },
  ]}
  deleteText={(e) => `Удалить ${e.key}? Приложения, которые её берут, останутся без значения.`}
  extras={[{ label: 'вставка', icon: Copy, title: 'Скопировать то, что вписать в приложение', run: async (e) => (await copyText(how(e.key)), '') }]}
/>
