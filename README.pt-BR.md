[English](README.md) · **Português**

# ofertas.app

Um radar de ofertas para poucas pessoas convidadas. Ele lê fontes públicas de promoções, compara cada oferta com os seus tópicos e avisa só do que combina: um push na hora para os tópicos urgentes, um resumo diário por e-mail e o app web. Um único binário Go serve a API e o app web, e os dados ficam num arquivo SQLite.

A primeira versão está sendo construída a partir do [design da v1](docs/superpowers/specs/2026-11-30-ofertas-design.md) e do seu [plano](docs/superpowers/plans/2026-11-30-ofertas-v1.md). O que existe hoje é o esqueleto: cadastro e login, as três telas (Ofertas, Tópicos, Fontes) ainda vazias e o schema do banco com as cinco fontes iniciais.

## O que vai fazer

- Ler quatro canais públicos do Telegram e o Promobit, a cada poucos minutos
- Juntar o mesmo produto postado por várias fontes numa oferta só
- Comparar as ofertas com os seus tópicos (termos que devem aparecer, termos dos quais um deve aparecer, termos que não podem aparecer, preço mínimo e máximo)
- Perguntar ao Claude sobre as combinações incertas, pelo seu próprio login do Claude Code, sem chave de API no app
- Enviar por ntfy as combinações dos tópicos urgentes e o resto num resumo diário por e-mail
- Atualização em tempo real entre abas e aparelhos, sem recarregar (SSE em `/api/events`)

## Várias pessoas

As contas são só por convite. A primeira conta é a administradora. Toda outra conta é criada com um código de convite de uso único, que o mantenedor gera no servidor (`sudo ofertas-invite`); não existe código fixo, e nada no app cria convite.

Por pessoa: os tópicos e as combinações deles, as decisões sobre elas (ocultar, confirmar, descartar), o código de notificação (o tópico ntfy da própria pessoa, mostrado em Ajustes e substituível lá) o resumo (endereço, hora, ligado ou desligado) e por quanto tempo uma oferta encerrada fica na lista (1, 3, 7, 15 ou 30 dias, ou nunca escondida; 3 por padrão). Uma oferta encerrada some da lista da pessoa depois do limite dela e é apagada para todos 30 dias depois de encerrar. Ninguém vê os dados de outra pessoa: pedir o id de outra pessoa dá 404.

Também por pessoa: as fontes. Cada pessoa segue os próprios canais (uma conta nova segue as cinco que já vêm), liga e desliga cada um e pode adicionar canais públicos do Telegram que mostram prévia na web (`t.me/s/<canal>`), até 15 canais seguidos. WhatsApp, grupos e conversas privadas não funcionam. Ninguém vê quais canais outra pessoa segue.

A administradora vê as pessoas com conta em Ajustes, em "Administração", e pode remover uma. Remover uma pessoa apaga os tópicos, as ofertas combinadas, as sessões, as fontes que ela segue e o código de convite que ela usou, e não dá para desfazer. Outra administradora e a própria conta da administradora não podem ser removidas. O comando de convite continua no servidor.

A administradora também pode pausar as buscas e definir de quanto em quanto tempo elas rodam, em Ajustes, em "Administração" ("Pausar buscas" e "Intervalo de busca", de 1 minuto a 24 horas). As duas opções valem para todas as pessoas e passam a valer em até um minuto, sem reiniciar. Com as buscas pausadas, nenhuma fonte é lida, a checagem de término não pergunta nada ao Promobit e "Buscar agora" fica desligado; as ofertas já encontradas, o resumo, as notificações delas e a revisão do Claude continuam. Retomar começa uma busca na hora. `OFERTAS_COLLECT=false` continua desligando todas as tarefas de fundo.

Compartilhado por todos: o catálogo de canais e a leitura deles (um canal seguido por várias pessoas é lido uma vez só), as ofertas, a checagem de término, a revisão do Claude com o limite diário, o servidor ntfy e o domínio de envio. Numa instalação nova, a primeira pessoa a se cadastrar vira administradora, então crie essa conta logo depois do primeiro deploy.

## Stack

- Go (1.26 ou mais novo), `net/http` com o roteador do Go 1.22+, `log/slog`
- SQLite via `modernc.org/sqlite` (Go puro, sem CGO)
- Sessões por cookie httpOnly, senhas com bcrypt
- App web: React, Vite e TypeScript, em `web/`

## Estrutura

```text
cmd/ofertas/          main: configuração, banco, servidor e tarefas de fundo; o comando invite
internal/api/         ligação HTTP e middleware, com um pacote por área: auth, e httpx para a infraestrutura comum
internal/config/      variáveis de ambiente
internal/db/          schema.sql, migrações, abertura e backup do banco
internal/events/      barramento de eventos por trás do SSE
web/                  app web (web/dist é embutido no binário)
docs/                 documentos de design, planos, operação e decisões
```

## Executando

```bash
OFERTAS_COOKIE_SECURE=false go run ./cmd/ofertas
```

No PowerShell:

```powershell
$env:OFERTAS_COOKIE_SECURE = 'false'; go run ./cmd/ofertas
```

O servidor escuta em `:8001`. Confira com `curl localhost:8001/healthz`. O app web é embutido a partir de `web/dist`, então rode `npm run build` em `web/` antes, ou use `npm run dev` lá para o servidor de desenvolvimento do Vite (com `OFERTAS_DEV=true`).

## Configuração

| Variável | Padrão | |
|---|---|---|
| `OFERTAS_ADDR` | `:8001` | endereço de escuta |
| `OFERTAS_DB_PATH` | `./data/ofertas.db` | arquivo SQLite |
| `OFERTAS_BACKUP_DIR` | `./data/backups` | backups diários |
| `OFERTAS_BACKUP_KEEP` | `14` | quantos backups manter |
| `OFERTAS_TZ` | `America/Sao_Paulo` | fuso que decide "hoje" e a hora do resumo |
| `OFERTAS_COOKIE_SECURE` | `true` | `false` só para desenvolvimento local em http |
| `OFERTAS_DEV` | `false` | permite CORS de `localhost:5173` |
| `OFERTAS_INTERNAL_ADDR` | `127.0.0.1:8101` | onde o listener interno escuta. Ele atende o `ofertas review` e nunca passa pelo proxy. O host deve ser `127.0.0.1`, `::1` ou `localhost` |
| `OFERTAS_INTERNAL_TOKEN` | vazio | token bearer do listener interno, no mínimo 32 caracteres. Vazio desliga o listener |
| `OFERTAS_POLL_INTERVAL` | `5m` | o intervalo padrão entre duas leituras das fontes (uma duração do Go, no mínimo `1m`). O intervalo que a administradora define em Ajustes vale no lugar dele |
| `OFERTAS_REVIEW_DAILY_CAP` | `60` | máximo de chamadas de revisão do Claude por dia |
| `OFERTAS_COLLECT` | `true` | `false` desliga as tarefas de fundo (sem ler fontes, sem notificações, sem resumo). Usado nos testes de ponta a ponta |
| `OFERTAS_PUBLIC_URL` | vazio | o endereço público do app, como `https://ofertas.example`. Vai no botão "Abrir no app" das notificações e no rodapé do resumo. Vazio deixa esses links de fora |
| `OFERTAS_NTFY_SERVER` | `https://ntfy.sh` | servidor ntfy que recebe os pushes. Precisa ser uma URL `https` |
| `OFERTAS_NTFY_TOPIC` | vazio | opcional, para atualização: o código de notificação dado à primeira conta, uma vez, na partida, só quando essa conta já existe. Numa instalação nova o cadastro dá à primeira conta um código aleatório, então a variável não muda nada. No mínimo 32 caracteres, aleatório: funciona como senha. Toda outra conta recebe um código aleatório próprio no cadastro, e cada pessoa pode trocar o seu em Ajustes. Os pushes não pedem outra variável além de `OFERTAS_NTFY_SERVER`, que tem um padrão; uma conta sem código não recebe nenhum |
| `OFERTAS_SMTP_ADDR` | vazio | servidor SMTP do resumo, `host:porta`, com STARTTLS. As três variáveis `OFERTAS_SMTP_*` ficam todas preenchidas ou todas vazias. O resumo fica ligado quando as três estão preenchidas e desligado quando estão vazias; cada pessoa escolhe então endereço, hora e chave em Ajustes |
| `OFERTAS_SMTP_USER` | vazio | usuário SMTP, que também é o remetente |
| `OFERTAS_SMTP_PASSWORD` | vazio | senha SMTP (uma senha de app de uma caixa criada só para este app) |
| `OFERTAS_DIGEST_TO` | vazio | opcional: o endereço padrão do resumo só da primeira conta, copiado uma vez na partida. As outras começam com o e-mail da conta, e cada pessoa pode mudar o seu em Ajustes. Só vale junto com as variáveis `OFERTAS_SMTP_*`, e é um endereço de e-mail de até 254 caracteres |
| `OFERTAS_INVITE_CODE` | removida | um código fixo que qualquer pessoa poderia reusar. Ignorada, remova: o servidor registra um aviso na partida e a variável não abre nada; use `sudo ofertas-invite` |
| `OFERTAS_DIGEST_FROM` | o usuário SMTP | remetente do resumo, como `Ofertas <ofertas@example.com>`. Necessário quando o usuário SMTP não é um endereço (no Resend é `resend`) |

## Testes

```bash
# backend
go vet ./...
go test -race ./...

# app web (dentro de web/)
npm run lint        # Biome
npm run typecheck
npm test            # testes de unidade e de componente
npm run build && npm run e2e   # navegador contra o binário Go de verdade, desktop e celular
```

O CI roda tudo isso, além de `gofmt`, `golangci-lint`, `govulncheck`, `npm audit`, zizmor e CodeQL.

## Banco de dados

`internal/db/schema.sql` é a base, na versão 1 (`PRAGMA user_version`), e já traz as cinco fontes e as configurações do resumo. Toda mudança depois do primeiro deploy é uma migração em `internal/db/migrations/` (`0002_...` leva o banco da versão 1 para a 2, e assim por diante), listada em `internal/db/db.go`. Ao iniciar, o servidor cria um banco novo (versão 0) a partir do `schema.sql` mais todas as migrações. Um banco numa versão mais antiga recebe só as migrações que faltam, no lugar e sem perder dados, cada uma na sua transação. Antes da primeira migração pendente num banco com dados, o servidor salva uma cópia ao lado dele (`ofertas.db.pre-v<N>.bak`, onde N é a versão anterior). Uma cópia anterior com o mesmo nome é mantida com a data no nome, e se a cópia falhar o app não inicia. Uma versão mais nova do que o binário conhece faz o app se recusar a iniciar, sem tocar no banco. Para mudar o schema, adicione a próxima migração. Nunca edite o `schema.sql` nem uma migração que já foi ao ar.

## API

Toda rota fica em `/api`. O usuário vem do cookie de sessão.

## Contribuindo

Toda mudança começa numa issue e termina num pull request que a referencia (`Closes #N`). Ao abrir uma issue aparecem formulários para bugs, funcionalidades e tarefas. Veja o [AGENTS.md](AGENTS.md) para as convenções, o [docs/decisions.md](docs/decisions.md) para saber por que as coisas são como são e o [docs/security.md](docs/security.md) para o modelo de ameaças.

## Licença

Apache-2.0.
