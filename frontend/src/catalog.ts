// Settings follow each image's own README. A game keeps its world in exactly one
// volume: backups rely on that.
export type GameField = {
  env: string
  label: string
  hint?: string
  default?: string
  options?: Record<string, string> // value: label
  type?: 'number' | 'password'
  minLength?: number
  required?: boolean
}

export type Game = {
  id: string
  name: string
  needs: string
  image: string
  data: string
  /** Host port players may change; without it the ports are fixed. */
  port?: number
  ports: (port: number) => string[]
  /** What players type to connect. */
  connect: string
  fields: GameField[]
  env?: string[]
  command?: string[]
  eula?: string
  stopTimeout: number
  /** The game reads commands from its own console. */
  commands?: boolean
  mods?: boolean
  hint?: string
}

const players: GameField = { env: 'MAX_PLAYERS', label: 'Najwięcej graczy', type: 'number', default: '20' }
const difficulty: GameField = {
  env: 'DIFFICULTY',
  label: 'Poziom trudności',
  default: 'normal',
  options: { peaceful: 'Pokojowy', easy: 'Łatwy', normal: 'Normalny', hard: 'Trudny' },
}
const minecraftEula = 'https://www.minecraft.net/eula'

export const games: Game[] = [
  {
    id: 'minecraft-java',
    name: 'Minecraft Java',
    needs: 'od 2 GB RAM',
    image: 'itzg/minecraft-server',
    data: '/data',
    port: 25565,
    ports: (p) => [`${p}:25565`],
    connect: '25565',
    fields: [
      { env: 'MOTD', label: 'Opis na liście serwerów', default: 'Serwer Minecraft' },
      { env: 'VERSION', label: 'Wersja', default: 'LATEST', hint: 'Najlepiej wpisz wersję, którą mają gracze, np. 1.21.4. LATEST to najnowsza przy każdym starcie, ale Paper bywa wtedy starszy niż gra. Dla istniejącego świata nie wpisuj wersji starszej niż dotychczasowa, bo go uszkodzi.' },
      { env: 'TYPE', label: 'Rodzaj', default: 'PAPER', options: { PAPER: 'Paper (wtyczki)', VANILLA: 'Zwykły, bez dodatków', FABRIC: 'Fabric (mody)', FORGE: 'Forge (mody)', NEOFORGE: 'NeoForge (mody)' } },
      { env: 'MEMORY', label: 'Pamięć dla gry', default: '2G', options: { '1G': '1 GB', '2G': '2 GB', '4G': '4 GB', '6G': '6 GB', '8G': '8 GB', '12G': '12 GB' } },
      difficulty,
      players,
    ],
    eula: minecraftEula,
    stopTimeout: 90,
    commands: true,
    mods: true,
    hint: 'Polecenia wpisuj bez ukośnika, np. op TwojNick, whitelist add Nick, say Cześć.',
  },
  {
    id: 'minecraft-bedrock',
    name: 'Minecraft Bedrock',
    needs: 'od 1 GB RAM',
    image: 'itzg/minecraft-bedrock-server',
    data: '/data',
    ports: () => ['19132:19132/tcp', '19140-19155:19140-19155/udp'],
    connect: '19132',
    fields: [{ env: 'SERVER_NAME', label: 'Nazwa serwera', default: 'Serwer Bedrock' }, difficulty, { ...players, default: '10' }],
    // Each player uses one UDP port, so 16 ports allow 16 players.
    env: ['SERVER_UDP_PORTS=<public_ip>:19140-19155:19140-19155'],
    eula: minecraftEula,
    stopTimeout: 60,
    commands: true,
    hint: 'Polecenia wpisuj bez ukośnika, np. say Cześć.',
  },
  {
    id: 'valheim',
    name: 'Valheim',
    needs: 'od 4 GB RAM',
    image: 'ghcr.io/community-valheim-tools/valheim-server',
    data: '/config',
    ports: () => ['2456-2457:2456-2457/udp'],
    connect: '2456',
    fields: [
      { env: 'SERVER_NAME', label: 'Nazwa serwera', default: 'Serwer Valheim' },
      { env: 'WORLD_NAME', label: 'Nazwa świata', default: 'Midgard' },
      { env: 'SERVER_PASS', label: 'Hasło dla graczy', type: 'password', minLength: 5, required: true, hint: 'Co najmniej 5 znaków, inne niż nazwa serwera.' },
      { env: 'SERVER_PUBLIC', label: 'Widoczny na publicznej liście', default: 'false', options: { false: 'Nie', true: 'Tak' } },
      { env: 'BEPINEX', label: 'Mody (BepInEx)', default: 'false', options: { false: 'Nie', true: 'Tak' }, hint: 'Włącz, jeśli chcesz wgrywać mody. Gracze zwykle muszą mieć te same.' },
    ],
    stopTimeout: 120,
    mods: true,
    hint: 'To powłoka kontenera. Valheim nie przyjmuje poleceń z konsoli serwera.',
  },
  {
    id: 'terraria',
    name: 'Terraria',
    needs: 'od 1 GB RAM',
    // Not `latest`: that is TShock, which lags months behind the game, and versions must match.
    image: 'ryshe/terraria:vanilla-latest',
    data: '/root/.local/share/Terraria/Worlds',
    port: 7777,
    ports: (p) => [`${p}:7777`],
    connect: '7777',
    fields: [],
    // Creates a medium world on the first start only.
    command: ['-world', '/root/.local/share/Terraria/Worlds/world.wld', '-autocreate', '2'],
    stopTimeout: 60,
    commands: true,
    hint: 'Lista poleceń: help',
  },
  {
    id: 'factorio',
    name: 'Factorio',
    needs: 'od 2 GB RAM',
    image: 'factoriotools/factorio:stable',
    data: '/factorio',
    port: 34197,
    ports: (p) => [`${p}:34197/udp`],
    connect: '34197',
    fields: [],
    stopTimeout: 60,
    commands: true,
    mods: true,
    hint: 'Polecenia zaczynają się od ukośnika, np. /players. Tekst bez ukośnika trafi na czat.',
  },
  {
    id: 'palworld',
    name: 'Palworld',
    needs: 'od 16 GB RAM',
    image: 'thijsvanloef/palworld-server-docker',
    data: '/palworld',
    ports: () => ['8211:8211/udp'],
    connect: '8211',
    fields: [
      { env: 'SERVER_NAME', label: 'Nazwa serwera', default: 'Serwer Palworld' },
      { env: 'SERVER_PASSWORD', label: 'Hasło dla graczy', type: 'password', required: true },
      { env: 'ADMIN_PASSWORD', label: 'Hasło administratora gry', type: 'password', required: true },
      { env: 'PLAYERS', label: 'Najwięcej graczy', type: 'number', default: '16' },
    ],
    stopTimeout: 60,
    hint: 'To powłoka kontenera, nie konsola gry.',
  },
]
