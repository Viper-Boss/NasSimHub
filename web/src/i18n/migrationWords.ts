const zh = {
  title: '加密迁移与定期演练',
  hint: '在 NAS 终端使用下方命令查看步骤。密钥与备份分开保管。恢复前停用旧主机，只写入新目录，授权需重新核对。'
}
const en: typeof zh = {
  title: 'Encrypted migration and scheduled drills',
  hint: 'Use the NAS terminal for instructions. Keep the key separate. Stop the old instance, restore into a new directory and review grants.'
}
export const migrationWords = (locale: string) => locale.startsWith('zh') ? zh : en
