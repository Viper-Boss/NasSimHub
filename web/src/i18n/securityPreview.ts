// The local fixture can preview account sessions, but it has no trust store
// or security journal. Never present sample data as security evidence.
const hints: Record<string, string> = {
  'zh-CN': '演示模式不读取设备信任记录和安全日志。连接网关后可在此查看。',
  'zh-TW': '示範模式不讀取裝置信任記錄與安全日誌。連上閘道後可在此查看。',
  'en-US': 'Connect to a gateway to see device trust records and the security journal. These are unavailable in the demo.',
  'ja-JP': 'デモではデバイスの信頼記録とセキュリティログを読み込みません。ゲートウェイに接続して確認してください。',
  'de-DE': 'Im Demomodus sind Gerätevertrauen und Sicherheitsprotokoll nicht verfügbar. Stellen Sie dazu eine Verbindung mit dem Gateway her.',
  'es-ES': 'Conéctate a una puerta de enlace para ver los registros de confianza de los dispositivos y el diario de seguridad. La demostración no los incluye.',
  'fr-FR': 'Connectez-vous à une passerelle pour consulter les données de confiance des appareils et le journal de sécurité. Ces données sont indisponibles en mode démo.',
  'pt-BR': 'Conecte-se a um gateway para ver os registros de confiança dos dispositivos e o diário de segurança. Esses dados não estão disponíveis na demonstração.',
  'vi-VN': 'Kết nối với cổng để xem hồ sơ tin cậy của thiết bị và nhật ký bảo mật. Chế độ xem thử không có các dữ liệu này.'
}

export function securityPreviewHint(locale: string): string {
  return hints[locale] ?? hints['en-US']!
}
