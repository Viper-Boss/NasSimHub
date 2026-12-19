// Kept with the lazy sign-in route instead of the authenticated workspace.
export const entryCopy = {
  'zh-CN': ['身在远方，','号码在身边。','通过家中的 NAS，随时收发短信、接打电话。','欢迎回来','登录 NasSimHub，管理你的通信设备。','输入用户名','输入密码','至少 {n} 个字符','再次输入密码','账号和数据保存在你的 NAS 上','严禁骚扰和诈骗。默认每天最多拨打 5 个不同号码，重复拨打同一号码不限次。'],
  'zh-TW': ['身在遠方，','號碼在身邊。','透過家中的 NAS，隨時收發簡訊、撥接電話。','歡迎回來','登入 NasSimHub，管理你的通訊裝置。','輸入使用者名稱','輸入密碼','至少 {n} 個字元','再次輸入密碼','帳號和資料儲存在你的 NAS 上','僅限個人合法使用，嚴禁騷擾與詐騙。預設每天可撥打 5 個不同號碼，重撥同一號碼不受此限制。'],
  'en-US': ['Away from home.','Still connected.','Send texts and take calls through your home NAS.','Welcome back','Sign in to manage your devices.','Enter your username','Enter your password','At least {n} characters','Repeat your password','Your account and data stay on your NAS','Personal use only. No harassment or fraud. By default you can call 5 distinct numbers per day. Repeat calls do not count.'],
  'ja-JP': ['離れていても、','番号はそばに。','自宅の NAS で SMS や通話を管理。','おかえりなさい','ログインして端末を管理します。','ユーザー名を入力','パスワードを入力','{n} 文字以上','もう一度入力','アカウントとデータは NAS に保存されます','個人利用専用。迷惑行為・詐欺は禁止です。初期設定では発信先は 1 日 5 番号まで。同一番号への再発信は対象外です。'],
  'vi-VN': ['Dù ở xa,','vẫn kết nối.','Nhắn tin và gọi điện qua NAS tại nhà.','Chào mừng trở lại','Đăng nhập để quản lý thiết bị.','Nhập tên người dùng','Nhập mật khẩu','Ít nhất {n} ký tự','Nhập lại mật khẩu','Tài khoản và dữ liệu lưu trên NAS của bạn','Chỉ dùng cá nhân. Cấm quấy rối, lừa đảo. Mặc định tối đa 5 số khác nhau mỗi ngày, không tính gọi lại.'],
  'de-DE': ['Auch unterwegs','erreichbar.','SMS und Anrufe über dein NAS zu Hause.','Willkommen zurück','Melde dich an, um Geräte zu verwalten.','Benutzername eingeben','Passwort eingeben','Mindestens {n} Zeichen','Passwort wiederholen','Konto und Daten liegen auf deinem NAS','Privatnutzung. Belästigung und Betrug sind verboten. Standardmäßig 5 unterschiedliche Rufnummern pro Tag. Wiederholungen zählen nicht.'],
  'es-ES': ['Lejos de casa,','siempre en línea.','Gestiona mensajes y llamadas desde tu NAS.','Te damos la bienvenida','Inicia sesión para gestionar tus dispositivos.','Introduce tu usuario','Introduce tu contraseña','Mínimo {n} caracteres','Repite la contraseña','Tu cuenta y datos se guardan en tu NAS','Solo para uso personal. Se prohíbe el acoso y el fraude. Por defecto se admiten 5 números distintos al día. Las rellamadas no cuentan.'],
  'fr-FR': ['Même en voyage,','gardez le lien.','SMS et appels via votre NAS à domicile.','Bon retour','Connectez-vous pour gérer vos appareils.','Votre identifiant','Votre mot de passe','Au moins {n} caractères','Répétez le mot de passe','Compte et données enregistrés sur votre NAS','Usage personnel uniquement. Harcèlement et fraude interdits. Par défaut, 5 numéros distincts par jour, hors rappels.'],
  'pt-BR': ['Longe de casa,','sempre perto.','Mensagens e chamadas pelo NAS de casa.','Boas-vindas','Entre para gerenciar seus dispositivos.','Digite seu usuário','Digite sua senha','Mínimo de {n} caracteres','Repita a senha','Conta e dados salvos no seu NAS','Uso pessoal. Assédio e fraude são proibidos. Por padrão, 5 números diferentes por dia. Repetições não contam.']
} as const

export function entryLabels(language: string) {
  const [first, second, intro, welcome, subtitle, user, pass, minimum, repeat, privacy, guard] =
    entryCopy[language as keyof typeof entryCopy] ?? entryCopy['en-US']
  return { first, second, intro, welcome, subtitle, user, pass, minimum, repeat, privacy, guard }
}
