import { describe, expect, it } from 'vitest'
import { secretRanges } from './ConfigEditor'

function maskedValues(source: string): string[] {
  return secretRanges(source).map(({ from, to }) => source.slice(from, to))
}

describe('Markdown credential masking', () => {
  it.each([
    { label: 'unquoted', route: 'user:draft-secret', values: ['draft-secret'] },
    { label: 'numeric', route: 'user:1234', values: ['1234'] },
    { label: 'unclosed double quote', route: 'user:"draft secret', values: ['"draft secret'] },
    { label: 'unclosed single quote', route: "user:'draft secret", values: ["'draft secret"] },
    { label: 'closed quote', route: 'user:"draft secret"', values: ['"draft secret"'] },
    { label: 'escaped at', route: String.raw`user:draft\@secret`, values: [String.raw`draft\@secret`] },
    { label: 'dangling escape', route: 'user:draft-secret\\', values: ['draft-secret\\'] },
    { label: 'deleted opening quote', route: 'user:draft@secret"@host:22', values: ['draft@secret"@host:22'] },
    { label: 'escape after address', route: 'user:draft-secret@host:22\\', values: ['draft-secret@host:22\\'] },
    { label: 'quoted username', route: '"name:part@literal":draft-secret', values: ['draft-secret'] },
    { label: 'last hop', route: 'first:previous@192.0.2.10:22 second:"draft @ secret', values: ['previous', '"draft @ secret'] },
  ])('hides an incomplete SSH credential $label', ({ route, values }) => {
    const source = '#主机\n##host\n' + route + '\n#私钥\n#socks池'
    expect(maskedValues(source), 'DRAFT_PASSWORD_VISIBLE_WITH_REVEAL_OFF').toEqual(values)
  })

  it.each([
    { label: 'missing address', route: 'user:draft-secret', value: 'draft-secret' },
    { label: 'literal at', route: 'user:draft@secret', value: 'draft@secret' },
    { label: 'incomplete address', route: 'user:draft-secret@192.0.2.10:', value: 'draft-secret@192.0.2.10:' },
    { label: 'URL credentials', route: 'socks5://user:draft%40secret', value: 'draft%40secret' },
    { label: 'literal whitespace', route: 'user:draft secret', value: 'draft secret' },
    { label: 'literal punctuation', route: 'user:draft:#@secret', value: 'draft:#@secret' },
  ])('hides an incomplete SOCKS credential $label', ({ route, value }) => {
    const source = '#socks池\n##pool\n' + route
    expect(maskedValues(source), 'DRAFT_PASSWORD_VISIBLE_WITH_REVEAL_OFF').toEqual([value])
  })

  it('keeps a literal SOCKS scheme inside the password masked', () => {
    const source = '#socks池\n##pool\nuser:draft:socks5://secret@192.0.2.10:1080'
    expect(maskedValues(source), 'DRAFT_PASSWORD_VISIBLE_WITH_REVEAL_OFF').toEqual(['draft:socks5://secret'])
  })

  it.each([
    ['p@ss', 'p@ss'],
    [String.raw`p\@ss`, String.raw`p\@ss`],
    ['p@middle@tail', 'p@middle@tail'],
    ['"space @ secret"', '"space @ secret"'],
    [String.raw`"escaped\"@secret"`, String.raw`"escaped\"@secret"`],
    ["'quoted @ secret'", "'quoted @ secret'"],
  ])('masks the whole SSH password token %s using the final address separator', (password, masked) => {
    for (const heading of ['#主机', '#主', '']) {
      const source = heading + '\n##host\nuser:' + password + '@192.0.2.10:22\n#私钥\n#socks池'
      expect(maskedValues(source), 'SSH_PASSWORD_MASK_BOUNDARY').toEqual([masked])
    }
  })

  it('keeps multi-hop password boundaries separate from keys, ports and the shell suffix', () => {
    const source = String.raw`#主机
##host
first:p@first@192.0.2.10:22  second:p\@second@[2001:db8::2]:2222  third@192.0.2.30:22 --keys ",,key:visible@name" ,/bin/zsh
#私钥
#socks池`
    expect(maskedValues(source), 'SSH_PASSWORD_MASK_BOUNDARY').toEqual(['p@first', String.raw`p\@second`])
  })

  it('does not mask quoted username punctuation or inline key-slot names', () => {
    const source = '#主机\n##host\n"name:part@literal"@192.0.2.10:22 --keys="key:visible@name"\n#私钥\n#socks池'
    expect(maskedValues(source), 'SSH_PASSWORD_MASK_BOUNDARY').toEqual([])
  })

  it.each(['p%40ss', 'p@ss', 'p:#@ss'])('masks the whole literal SOCKS password %s', (password) => {
    const source = '#socks池\n##pool\nuser:' + password + '@192.0.2.1:1080'
    expect(maskedValues(source)).toEqual([password])
  })

  it('masks inert legacy credentials including escaped quotes and newlines', () => {
    const recovery = JSON.stringify(['legacy@password', 'escaped"password\nvalue'])
    const source = '#主机\n##host\nu@192.0.2.1:22\n###待核对旧密码\n' + recovery + '\n#私钥\n#socks池'
    expect(maskedValues(source)).toEqual([recovery])
  })
  it('masks inline SSH/SOCKS passwords and optional password fields', () => {
    const source = `#主机
##host
uhome:"EXAMPLE_PASSWORD_2"@192.0.2.20:41122
###sudo密码
sudo-secret
###root密码
root-secret
#私钥
##key
###口令
key-secret
###私钥
-----BEGIN OPENSSH PRIVATE KEY-----
visible-key-body
-----END OPENSSH PRIVATE KEY-----
#socks池
##pool
EXAMPLE_PROXY_USER:EXAMPLE_PROXY_PASSWORD@192.0.2.60:1080`
    expect(maskedValues(source)).toEqual([
      '"EXAMPLE_PASSWORD_2"',
      'sudo-secret',
      'root-secret',
      'key-secret',
      'EXAMPLE_PROXY_PASSWORD',
    ])
    expect(maskedValues(source)).not.toContain('visible-key-body')
  })

  it('does not treat host ports or headings as secrets', () => {
    const source = `#主机
##host
user@192.0.2.10:22 next@[2001:db8::1]:2222 --keys ",,key:visible" --keys="key:visible"
user@host:22"
###root私钥
key:visible
#私钥
##key
Proc-Type: 4,ENCRYPTED
DEK-Info: AES-256-CBC,ABC
#socks池
##ipv4
192.0.2.20:1080
##ipv6
[2001:db8::2]:1080
##hostname
proxy.example:1080
##url
socks5://proxy.example:1080`
    expect(secretRanges(source)).toEqual([])
  })
})
