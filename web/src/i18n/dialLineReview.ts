const labels: Record<string, { missing: string; changed: string }> = {
  'zh-CN': {
    missing: '无法确认原线路。请在上方选择拨出线路。',
    changed: '原线路的 SIM 卡可能已更换。请重新选择拨出线路。'
  },
  'zh-TW': {
    missing: '無法確認原線路。請在上方選擇撥出線路。',
    changed: '原線路的 SIM 卡可能已更換。請重新選擇撥出線路。'
  },
  'en-US': {
    missing: 'The original line could not be verified. Choose an outgoing line above.',
    changed: 'The SIM may have changed. Select the outgoing line again.'
  },
  'de-DE': {
    missing: 'Die ursprüngliche Leitung ist unbekannt. Wählen Sie oben eine Leitung aus.',
    changed: 'Die SIM-Karte wurde möglicherweise gewechselt. Wählen Sie die Leitung erneut aus.'
  },
  'fr-FR': {
    missing: 'La ligne d’origine est inconnue. Choisissez une ligne sortante ci-dessus.',
    changed: 'La carte SIM a peut-être changé. Sélectionnez à nouveau la ligne sortante.'
  },
  'es-ES': {
    missing: 'No se pudo verificar la línea original. Elige una línea de salida arriba.',
    changed: 'Es posible que haya cambiado la SIM. Vuelve a elegir la línea de salida.'
  },
  'pt-BR': {
    missing: 'Não foi possível verificar a linha original. Escolha uma linha de saída acima.',
    changed: 'O cartão SIM pode ter mudado. Escolha a linha de saída novamente.'
  },
  'ja-JP': {
    missing: '元の回線を確認できません。上で発信回線を選択してください。',
    changed: 'SIM カードが交換された可能性があります。発信回線を選び直してください。'
  },
  'vi-VN': {
    missing: 'Không xác minh được đường dây ban đầu. Hãy chọn đường dây gọi đi ở trên.',
    changed: 'Có thể thẻ SIM đã thay đổi. Hãy chọn lại đường dây gọi đi.'
  }
}

export function dialLineReview(locale: string, reason: 'missing' | 'changed'): string {
  return (labels[locale] || labels['en-US']!)[reason]
}
