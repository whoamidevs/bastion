<script lang="ts">
  import { cf, listOf } from '../../lib/coolify';
  import Entities, { type Item } from './Entities.svelte';
  import type { Field, Group } from './Fields.svelte';
  import { PlugZap } from 'lucide-svelte';

  let { server }: { server: string } = $props();
  let keys = $state<[string, string][]>([]);
  $effect(() => {
    cf(server, 'GET', '/security/keys').then((r) => (keys = listOf(r).filter((k) => !k.is_git_related).map((k) => [k.uuid, k.name]))).catch(() => (keys = []));
  });
  const kinds: [string, string][] = [['s3', 'S3 (Amazon, MinIO, Backblaze и подобные)'], ['sftp', 'другой сервер по SFTP'], ['ftps', 'FTPS'], ['webdav', 'WebDAV (Nextcloud и подобные)']];
  const examples: Record<string, string> = { s3: 'https://s3.eu-central-1.amazonaws.com', sftp: 'sftp://example.com:22/backups', ftps: 'ftps://example.com:21/backups', webdav: 'https://cloud.example.com/remote.php/dav/files/me/backups' };
  function fields(i: Item | null, v: Item): Group[] {
    const type = String(v.type || 's3');
    const s3 = type === 's3';
    const f: Field[] = [];
    if (!i) f.push({ key: 'type', label: 'Какое', type: 'select', options: kinds, hint: 'Потом сменить нельзя.' });
    f.push({ key: 'name', label: 'Название', required: true });
    f.push({ key: 'endpoint', label: 'Адрес', required: true, wide: true, placeholder: examples[type], hint: s3 ? 'Его даёт хостинг хранилища.' : 'Вместе с папкой для копий.' });
    if (s3) f.push({ key: 'bucket', label: 'Бакет', required: true, placeholder: 'backups' }, { key: 'region', label: 'Регион', placeholder: 'us-east-1' });
    f.push({ key: 'key', label: s3 ? 'Ключ доступа' : 'Логин', required: !i });
    f.push({ key: 'secret', label: s3 ? 'Секретный ключ' : 'Пароль', type: 'secret', required: !i && (s3 || type !== 'sftp') });
    if (type === 'sftp') f.push({ key: 'private_key_uuid', label: 'Или вход по ключу', type: 'select', options: [['', 'нет, по паролю'], ...keys] });
    if (s3) f.push({ key: 'use_path_style_endpoint', label: 'Имя бакета в пути, а не в адресе', type: 'bool', hint: 'Обычно включено. Выключите для Alibaba Cloud, Tencent Cloud и Volcengine.' });
    return [{ fields: f }];
  }
</script>

<div class="card">
  <Entities
    {server}
    path="/s3-storages"
    about="Место вне сервера, куда Coolify кладёт резервные копии. Если сервер пропадёт, копии останутся."
    addLabel="хранилище"
    empty="Хранилищ нет: копии лежат только на самом сервере."
    {fields}
    defaults={{ type: 's3', region: 'us-east-1', use_path_style_endpoint: true }}
    sub={(s) => [s.endpoint, s.bucket].filter(Boolean).join(' · ')}
    pill={(s) => (s.is_usable ? ['mint', 'работает'] : ['amber', 'не проверено'])}
    deleteText={(s) => `Убрать хранилище «${s.name}»? Копии в нём останутся, но новые туда не попадут.`}
    extras={[
      {
        label: 'проверить',
        icon: PlugZap,
        run: async (s) => {
          const r = await cf<any>(server, 'POST', `/s3-storages/${s.uuid}/validate`);
          if (!r?.valid) throw new Error(`Хранилище «${s.name}» не отвечает как надо.\nТехнически: ${r?.message ?? ''}`);
          return `Хранилище «${s.name}» работает.`;
        },
      },
    ]}
  />
</div>
