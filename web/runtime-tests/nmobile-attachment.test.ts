import { it, expect } from 'vitest'
import { allowedPreview, downloadName, attachmentCopy } from '../src/views/nmobileMedia'
it('keeps unknown formats inert and filenames local',()=>{
 expect(allowedPreview('image/svg+xml')).toBe(false)
 expect(allowedPreview('text/html')).toBe(false)
 expect(allowedPreview('audio/webm')).toBe(true)
 expect(downloadName('../voice.exe','application/octet-stream')).toBe('nMobile-___voice_exe.bin')
 expect(downloadName('one','image/jpeg')).toBe('nMobile-one.jpg')
 expect(attachmentCopy('en').queued).toBe('Queued')
})
