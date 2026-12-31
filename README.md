<div align="center">

<img src="docs/images/logo.png" width="140" alt="The mark of capibox: the head of a capybara">

# capibox

**Run containers on your own server, with one program that looks after them.**

[![License: Apache 2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE)
[![CI](https://github.com/capikit/capibox/actions/workflows/ci.yml/badge.svg)](https://github.com/capikit/capibox/actions/workflows/ci.yml)
[![Security](https://github.com/capikit/capibox/actions/workflows/security.yml/badge.svg)](https://github.com/capikit/capibox/actions/workflows/security.yml)
[![Go](https://img.shields.io/badge/Go-single%20binary-00ADD8.svg)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-Linux-lightgrey.svg)](https://kernel.org/)

[English](#english) · [Português](#português) · [Español](#español)

</div>

---

<a name="english"></a>

## 🇺🇸 English

> capibox is in beta (0.x): it works and it is tested, and things may still change before 1.0. There is no signed release yet, so the installer finds nothing to install: until then, build it from the code.

You say what you want in a YAML file, with a command or in the browser. capibox starts it, checks that it works, opens it at an address with HTTPS and starts it again when it fails.

```yaml
# site.yaml
kind: container
name: site
image: nginx:1.27-alpine
port: 80
copies: 2
health: /
---
kind: domain
name: shop.example.com
to: site
```

```bash
capibox apply -f site.yaml
```

Two copies start, and `https://shop.example.com` leads to them. Change the image and apply the file again: new copies start and are checked before the old ones go, so the address keeps answering.

### Why it exists

- **Simple:** a single program on the server. There is no database, web server or other container program to install, and all it keeps is in one folder.
- **Direct:** few kinds of thing, each a short file. The file, the command, the browser and the API use the same names for the same things.
- **Careful:** it checks what it starts. An update that does not work goes back by itself, and when something fails it says where and what to do.
- **Safe:** containers run without root, passwords are kept encrypted, and each person sees only the workspaces they belong to.

The panel is in English, Portuguese and Spanish, for a computer and for a phone.

It has two sisters, and each works alone: [capiops](https://github.com/capikit/capiops) looks after many servers over SSH, and [capiflow](https://github.com/capikit/capiflow) runs workflows.

### Install

On a server, this installs it and starts it as a service. It needs a 64-bit Linux, PC or ARM, with systemd:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sudo sh -s -- --server
```

On your own computer, this installs only the command, for you alone and without root:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sh
```

To build it from the code you need [Go](https://go.dev) 1.27 and [Bun](https://bun.sh) 1.5 or newer. `make build` makes `dist/capibox`.

To let Tab complete commands, options and names, put this at the end of `~/.zshrc` (for bash and fish, see `capibox completion`):

```bash
source <(capibox completion zsh)
```

### The first five minutes

#### On a server, with a domain

**1. Point two names to the server.** Where you bought the domain, create two records of type `A` with the address of the server: `capibox.example.com`, for the panel, and `shop.example.com`, for the first container. Let ports 80 and 443 in.

**2. Install it.** Connect with `ssh root@192.0.2.10` and run:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sudo sh -s -- --server --public-ports
```

**3. Create your account.** The first one is the administrator of the server. This asks for the password:

```bash
sudo capibox local user create --email ana@example.com --name Ana
```

**4. Turn HTTPS on.** In `/opt/capibox/config.yaml`, find these lines and change what comes after the colon:

```yaml
public_host: capibox.example.com
acme:
  enabled: true
  email: ana@example.com
```

```bash
sudo capibox local restart
```

In a minute or two the panel opens at `https://capibox.example.com`. The certificates come from Let's Encrypt, and capibox renews them by itself.

**5. Run the first container.** Save the file at the top of this page as `site.yaml` and apply it:

```bash
sudo capibox apply -f site.yaml
```

Open `https://shop.example.com`. When it does not answer, this says where the way to it stops and what to do:

```bash
sudo capibox domain why shop.example.com
```

**6. Work from your own computer.** Install the command there and sign in once. You do not need SSH any more:

```bash
capibox login https://capibox.example.com
```

#### On your own computer, without root

The computer has to run Linux. The second line makes the master key, which encrypts the passwords you save:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sh
capibox local keygen > ~/capibox.key
chmod 600 ~/capibox.key
capibox local run --master-key-file ~/capibox.key
```

Open `http://127.0.0.1:7171` and create your account. Then, in another terminal:

```bash
capibox container create site --image nginx:1.27-alpine --port 80
capibox domain create site.localhost --to site
```

`http://site.localhost:7171` answers. `Ctrl+C` in the first terminal stops capibox. If it says that containers are unavailable, see [Try it on your own computer](docs/install.md#try-it-on-your-own-computer).

Something went wrong? See [Troubleshooting](docs/troubleshooting.md).

### The commands

| I want to | Command |
|---|---|
| Keep a program running | `capibox container create site --image nginx:1.27-alpine --port 80` |
| Open it at an address | `capibox domain create shop.example.com --to site` |
| Update it | `capibox container edit site --image nginx:1.28-alpine` |
| Go back to the version before | `capibox container rollback site` |
| See whether everything works | `capibox status` |
| Know why something does not work | `capibox container why site` |
| Read what a program writes | `capibox container logs site -f` |
| Get into it | `capibox container shell site` |
| Run something once, to the end | `capibox run alpine:3 -- date` |
| Run something every night | `capibox job create night --image alpine:3 --schedule "0 3 * * *" --command date` |
| Save a password | `capibox secret create db --generate password` |
| See what is running now | `capibox running` |
| See what happened | `capibox events` |
| See what a file would change | `capibox diff -f site.yaml` |
| Apply a file, or a folder of them | `capibox apply -f site.yaml` |
| Write what exists to a file | `capibox export container site -o site.yaml` |
| See the fields of a file | `capibox explain container` |
| Change workspace or server | `capibox use` |
| Update the server | `capibox admin update` |

The commands follow a single rule: **the kind of thing and what to do with it**, like `capibox container list`. The kinds you use every day are `container`, `domain`, `job`, `volume` and `secret`, and the verbs repeat: `list`, `show`, `create`, `edit`, `delete`. What is about all the kinds stands alone, like `status` and `apply`.

A command that changes something says first where: the server and the workspace. All of them have `--help`.

### In the browser

The panel does the same things, on a computer or on a phone:

![The page of a container in the panel: whether it works, the way to it from the domain to the copies, and its details](docs/images/container.png)

**The path to it** is what `capibox container why` prints: the domain, HTTPS, the firewall and the copies, each with its state.

### The guides

1. [Install](docs/install.md): a server with HTTPS, your own computer, and what the installer makes.
2. [Containers](docs/containers.md): run a program, update it, go back, and look inside it.
3. [Domains](docs/domains.md): addresses with HTTPS, private networks and published ports.
4. [Firewalls and networks](docs/firewall.md): who may come in, and who talks to whom.
5. [Jobs](docs/jobs.md): what runs to the end, when asked or on a schedule.
6. [Volumes, secrets and configs](docs/volumes-and-secrets.md): the files, passwords and settings of containers.
7. [Images](docs/images.md): private registries, and images built on the server.
8. [Files](docs/files.md): everything in YAML, kept in Git and applied by itself.
9. [The command](docs/command.md): servers, workspaces, and output for scripts.
10. [People](docs/people.md): workspaces, projects, roles, limits and API keys.
11. [API and AI agents](docs/api.md): use it from other programs.
12. [Backups](docs/backups.md): make them, keep them and restore them.
13. [Update](docs/update.md): a new version, by hand or by itself.
14. [Settings](docs/settings.md): the options and where they live.
15. [Safety](docs/safety.md): what protects the server, and what is up to you.
16. [Troubleshooting](docs/troubleshooting.md): what each message means.
17. [Internals](docs/internals.md): how it works inside.
18. [Development](docs/development.md): set up, test and change the code.

### License

[Apache 2.0](LICENSE), and [NOTICE](NOTICE) names what comes from others. A security problem is reported as [SECURITY.md](SECURITY.md) says.

---

<a name="português"></a>

## 🇧🇷 Português

**Rode contêineres no seu próprio servidor, com um programa só que cuida deles.**

> O capibox está em beta (0.x): funciona e é testado, e ainda pode mudar antes da versão 1.0. Ainda não há uma versão assinada, e o instalador não encontra o que instalar: até lá, compile a partir do código.

Você diz o que quer em um arquivo YAML, com um comando ou pelo navegador. O capibox inicia, confere se funciona, abre em um endereço com HTTPS e inicia de novo quando falha.

```yaml
# site.yaml
kind: container
name: site
image: nginx:1.27-alpine
port: 80
copies: 2
health: /
---
kind: domain
name: shop.example.com
to: site
```

```bash
capibox apply -f site.yaml
```

Duas cópias iniciam, e `https://shop.example.com` leva até elas. Mude a imagem e aplique o arquivo de novo: as cópias novas iniciam e são conferidas antes de as antigas saírem, então o endereço não para de responder.

### Por que ele existe

- **Simples:** um programa só no servidor. Não há banco de dados, servidor web nem outro programa de contêineres para instalar, e tudo o que ele guarda fica em uma pasta.
- **Direto:** poucos tipos de coisa, cada um em um arquivo curto. O arquivo, o comando, o navegador e a API usam os mesmos nomes para as mesmas coisas.
- **Cuidadoso:** ele confere o que inicia. Uma atualização que não funciona volta sozinha, e quando algo falha ele diz onde e o que fazer.
- **Seguro:** os contêineres rodam sem root, as senhas ficam cifradas, e cada pessoa vê só os workspaces de que faz parte.

O painel é em inglês, português e espanhol, para computador e celular.

Ele tem dois irmãos, e cada um funciona sozinho: o [capiops](https://github.com/capikit/capiops) cuida de vários servidores por SSH, e o [capiflow](https://github.com/capikit/capiflow) roda fluxos de trabalho.

### Instalação

Em um servidor, isto instala e deixa rodando como serviço. Precisa de um Linux de 64 bits, PC ou ARM, com systemd:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sudo sh -s -- --server
```

No seu computador, isto instala só o comando, para você e sem root:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sh
```

Para montar a partir do código, você precisa de [Go](https://go.dev) 1.27 e [Bun](https://bun.sh) 1.5 ou mais novo. `make build` cria `dist/capibox`.

Para o Tab completar comandos, opções e nomes, ponha isto no fim do `~/.zshrc` (para bash e fish, veja `capibox completion`):

```bash
source <(capibox completion zsh)
```

### Os primeiros cinco minutos

#### Em um servidor, com um domínio

**1. Aponte dois nomes para o servidor.** Onde você comprou o domínio, crie dois registros do tipo `A` com o endereço do servidor: `capibox.example.com`, para o painel, e `shop.example.com`, para o primeiro contêiner. Libere as portas 80 e 443.

**2. Instale.** Entre com `ssh root@192.0.2.10` e rode:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sudo sh -s -- --server --public-ports
```

**3. Crie a sua conta.** A primeira é a do administrador do servidor. Este comando pergunta a senha:

```bash
sudo capibox local user create --email ana@example.com --name Ana
```

**4. Ligue o HTTPS.** Em `/opt/capibox/config.yaml`, ache estas linhas e mude o que vem depois dos dois-pontos:

```yaml
public_host: capibox.example.com
acme:
  enabled: true
  email: ana@example.com
```

```bash
sudo capibox local restart
```

Em um ou dois minutos o painel abre em `https://capibox.example.com`. Os certificados vêm do Let's Encrypt, e o capibox os renova sozinho.

**5. Rode o primeiro contêiner.** Salve o arquivo do começo como `site.yaml` e aplique:

```bash
sudo capibox apply -f site.yaml
```

Abra `https://shop.example.com`. Quando não responder, este comando diz onde o caminho para e o que fazer:

```bash
sudo capibox domain why shop.example.com
```

**6. Trabalhe do seu computador.** Instale o comando nele e entre uma vez. Você não precisa mais de SSH:

```bash
capibox login https://capibox.example.com
```

#### No seu computador, sem root

O computador precisa rodar Linux. A segunda linha cria a chave mestra, que cifra as senhas que você guardar:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sh
capibox local keygen > ~/capibox.key
chmod 600 ~/capibox.key
capibox local run --master-key-file ~/capibox.key
```

Abra `http://127.0.0.1:7171` e crie a sua conta. Depois, em outro terminal:

```bash
capibox container create site --image nginx:1.27-alpine --port 80
capibox domain create site.localhost --to site
```

`http://site.localhost:7171` responde. `Ctrl+C` no primeiro terminal encerra o capibox. Se ele disser que os contêineres não estão disponíveis, veja [Try it on your own computer](docs/install.md#try-it-on-your-own-computer).

Algo deu errado? Veja [Troubleshooting](docs/troubleshooting.md).

### Os comandos

| Eu quero | Comando |
|---|---|
| Deixar um programa rodando | `capibox container create site --image nginx:1.27-alpine --port 80` |
| Abrir em um endereço | `capibox domain create shop.example.com --to site` |
| Atualizar | `capibox container edit site --image nginx:1.28-alpine` |
| Voltar para a versão anterior | `capibox container rollback site` |
| Ver se está tudo funcionando | `capibox status` |
| Saber por que algo não funciona | `capibox container why site` |
| Ler o que um programa escreve | `capibox container logs site -f` |
| Entrar nele | `capibox container shell site` |
| Rodar algo uma vez, até o fim | `capibox run alpine:3 -- date` |
| Rodar algo toda noite | `capibox job create night --image alpine:3 --schedule "0 3 * * *" --command date` |
| Guardar uma senha | `capibox secret create db --generate password` |
| Ver o que está rodando agora | `capibox running` |
| Ver o que aconteceu | `capibox events` |
| Ver o que um arquivo mudaria | `capibox diff -f site.yaml` |
| Aplicar um arquivo, ou uma pasta deles | `capibox apply -f site.yaml` |
| Gravar o que existe em um arquivo | `capibox export container site -o site.yaml` |
| Ver os campos de um arquivo | `capibox explain container` |
| Mudar de workspace ou de servidor | `capibox use` |
| Atualizar o servidor | `capibox admin update` |

Os comandos seguem uma regra só: **o tipo de coisa e o que fazer com ela**, como `capibox container list`. Os tipos do dia a dia são `container`, `domain`, `job`, `volume` e `secret`, e os verbos se repetem: `list`, `show`, `create`, `edit`, `delete`. O que vale para todos os tipos fica sozinho, como `status` e `apply`.

Um comando que muda algo diz antes onde: o servidor e o workspace. Todos têm `--help`.

### No navegador

O painel faz as mesmas coisas, no computador ou no celular:

![A página de um contêiner no painel: se ele funciona, o caminho do domínio até as cópias, e os detalhes](docs/images/container.png)

**O caminho até ele** é o que `capibox container why` mostra: o domínio, o HTTPS, o firewall e as cópias, cada um com o seu estado.

### Os guias

Os guias estão em inglês.

1. [Instalar](docs/install.md): um servidor com HTTPS, o seu computador, e o que o instalador cria.
2. [Contêineres](docs/containers.md): rodar um programa, atualizar, voltar atrás e olhar por dentro.
3. [Domínios](docs/domains.md): endereços com HTTPS, redes privadas e portas publicadas.
4. [Firewalls e redes](docs/firewall.md): quem pode entrar, e quem fala com quem.
5. [Jobs](docs/jobs.md): o que roda até o fim, quando pedido ou com hora marcada.
6. [Volumes, secrets e configs](docs/volumes-and-secrets.md): os arquivos, as senhas e os ajustes dos contêineres.
7. [Imagens](docs/images.md): registries privados, e imagens montadas no servidor.
8. [Arquivos](docs/files.md): tudo em YAML, guardado no Git e aplicado sozinho.
9. [O comando](docs/command.md): servidores, workspaces, e saída para scripts.
10. [Pessoas](docs/people.md): workspaces, projetos, papéis, limites e chaves de API.
11. [API e agentes de IA](docs/api.md): usar a partir de outros programas.
12. [Backups](docs/backups.md): fazer, guardar e restaurar.
13. [Atualizar](docs/update.md): uma versão nova, à mão ou sozinha.
14. [Configurações](docs/settings.md): as opções e onde elas ficam.
15. [Segurança](docs/safety.md): o que protege o servidor, e o que depende de você.
16. [Problemas](docs/troubleshooting.md): o que cada mensagem quer dizer.
17. [Por dentro](docs/internals.md): como funciona.
18. [Desenvolvimento](docs/development.md): preparar, testar e mudar o código.

### Licença

[Apache 2.0](LICENSE), e [NOTICE](NOTICE) diz o que vem de outros. Para avisar sobre um problema de segurança, veja [SECURITY.md](SECURITY.md).

---

<a name="español"></a>

## 🇪🇸 Español

**Ejecuta contenedores en tu propio servidor, con un solo programa que cuida de ellos.**

> capibox está en beta (0.x): funciona y está probado, y todavía puede cambiar antes de la versión 1.0. Todavía no hay una versión firmada, y el instalador no encuentra qué instalar: hasta entonces, compílalo a partir del código.

Dices lo que quieres en un archivo YAML, con un comando o en el navegador. capibox lo inicia, comprueba que funciona, lo abre en una dirección con HTTPS y lo inicia de nuevo cuando falla.

```yaml
# site.yaml
kind: container
name: site
image: nginx:1.27-alpine
port: 80
copies: 2
health: /
---
kind: domain
name: shop.example.com
to: site
```

```bash
capibox apply -f site.yaml
```

Se inician dos copias, y `https://shop.example.com` lleva a ellas. Cambia la imagen y aplica el archivo otra vez: las copias nuevas se inician y se comprueban antes de que salgan las viejas, así que la dirección no deja de responder.

### Por qué existe

- **Simple:** un solo programa en el servidor. No hay base de datos, servidor web ni otro programa de contenedores que instalar, y todo lo que guarda está en una carpeta.
- **Directo:** pocos tipos de cosas, cada uno en un archivo corto. El archivo, el comando, el navegador y la API usan los mismos nombres para las mismas cosas.
- **Cuidadoso:** comprueba lo que inicia. Una actualización que no funciona vuelve atrás sola, y cuando algo falla dice dónde y qué hacer.
- **Seguro:** los contenedores se ejecutan sin root, las contraseñas se guardan cifradas, y cada persona ve solo los espacios de trabajo a los que pertenece.

El panel está en inglés, portugués y español, para ordenador y móvil.

Tiene dos hermanos, y cada uno funciona solo: [capiops](https://github.com/capikit/capiops) cuida de muchos servidores por SSH, y [capiflow](https://github.com/capikit/capiflow) ejecuta flujos de trabajo.

### Instalación

En un servidor, esto lo instala y lo deja en marcha como servicio. Necesita un Linux de 64 bits, PC o ARM, con systemd:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sudo sh -s -- --server
```

En tu ordenador, esto instala solo el comando, para ti y sin root:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sh
```

Para compilarlo desde el código necesitas [Go](https://go.dev) 1.27 y [Bun](https://bun.sh) 1.5 o más nuevo. `make build` crea `dist/capibox`.

Para que el Tab complete comandos, opciones y nombres, pon esto al final de `~/.zshrc` (para bash y fish, mira `capibox completion`):

```bash
source <(capibox completion zsh)
```

### Los primeros cinco minutos

#### En un servidor, con un dominio

**1. Apunta dos nombres al servidor.** Donde compraste el dominio, crea dos registros de tipo `A` con la dirección del servidor: `capibox.example.com`, para el panel, y `shop.example.com`, para el primer contenedor. Deja entrar los puertos 80 y 443.

**2. Instálalo.** Entra con `ssh root@192.0.2.10` y ejecuta:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sudo sh -s -- --server --public-ports
```

**3. Crea tu cuenta.** La primera es la del administrador del servidor. Este comando pide la contraseña:

```bash
sudo capibox local user create --email ana@example.com --name Ana
```

**4. Activa HTTPS.** En `/opt/capibox/config.yaml`, busca estas líneas y cambia lo que va después de los dos puntos:

```yaml
public_host: capibox.example.com
acme:
  enabled: true
  email: ana@example.com
```

```bash
sudo capibox local restart
```

En uno o dos minutos el panel se abre en `https://capibox.example.com`. Los certificados vienen de Let's Encrypt, y capibox los renueva solo.

**5. Ejecuta el primer contenedor.** Guarda el archivo del principio como `site.yaml` y aplícalo:

```bash
sudo capibox apply -f site.yaml
```

Abre `https://shop.example.com`. Cuando no responde, este comando dice dónde se corta el camino y qué hacer:

```bash
sudo capibox domain why shop.example.com
```

**6. Trabaja desde tu ordenador.** Instala allí el comando y entra una vez. Ya no necesitas SSH:

```bash
capibox login https://capibox.example.com
```

#### En tu ordenador, sin root

El ordenador tiene que usar Linux. La segunda línea crea la clave maestra, que cifra las contraseñas que guardas:

```bash
curl -fsSL https://raw.githubusercontent.com/capikit/capibox/main/deploy/install.sh | sh
capibox local keygen > ~/capibox.key
chmod 600 ~/capibox.key
capibox local run --master-key-file ~/capibox.key
```

Abre `http://127.0.0.1:7171` y crea tu cuenta. Después, en otro terminal:

```bash
capibox container create site --image nginx:1.27-alpine --port 80
capibox domain create site.localhost --to site
```

`http://site.localhost:7171` responde. `Ctrl+C` en el primer terminal cierra capibox. Si dice que los contenedores no están disponibles, mira [Try it on your own computer](docs/install.md#try-it-on-your-own-computer).

¿Algo salió mal? Mira [Troubleshooting](docs/troubleshooting.md).

### Los comandos

| Quiero | Comando |
|---|---|
| Dejar un programa en marcha | `capibox container create site --image nginx:1.27-alpine --port 80` |
| Abrirlo en una dirección | `capibox domain create shop.example.com --to site` |
| Actualizarlo | `capibox container edit site --image nginx:1.28-alpine` |
| Volver a la versión anterior | `capibox container rollback site` |
| Ver si todo funciona | `capibox status` |
| Saber por qué algo no funciona | `capibox container why site` |
| Leer lo que escribe un programa | `capibox container logs site -f` |
| Entrar en él | `capibox container shell site` |
| Ejecutar algo una vez, hasta el final | `capibox run alpine:3 -- date` |
| Ejecutar algo cada noche | `capibox job create night --image alpine:3 --schedule "0 3 * * *" --command date` |
| Guardar una contraseña | `capibox secret create db --generate password` |
| Ver qué está en marcha ahora | `capibox running` |
| Ver qué ha pasado | `capibox events` |
| Ver qué cambiaría un archivo | `capibox diff -f site.yaml` |
| Aplicar un archivo, o una carpeta de ellos | `capibox apply -f site.yaml` |
| Escribir en un archivo lo que existe | `capibox export container site -o site.yaml` |
| Ver los campos de un archivo | `capibox explain container` |
| Cambiar de espacio de trabajo o de servidor | `capibox use` |
| Actualizar el servidor | `capibox admin update` |

Los comandos siguen una sola regla: **el tipo de cosa y qué hacer con ella**, como `capibox container list`. Los tipos de cada día son `container`, `domain`, `job`, `volume` y `secret`, y los verbos se repiten: `list`, `show`, `create`, `edit`, `delete`. Lo que vale para todos los tipos va solo, como `status` y `apply`.

Un comando que cambia algo dice antes dónde: el servidor y el espacio de trabajo. Todos tienen `--help`.

### En el navegador

El panel hace las mismas cosas, en el ordenador o en el móvil:

![La página de un contenedor en el panel: si funciona, el camino desde el dominio hasta las copias, y sus detalles](docs/images/container.png)

**El camino hasta él** es lo que muestra `capibox container why`: el dominio, HTTPS, el firewall y las copias, cada uno con su estado.

### Las guías

Las guías están en inglés.

1. [Instalar](docs/install.md): un servidor con HTTPS, tu ordenador, y lo que crea el instalador.
2. [Contenedores](docs/containers.md): ejecutar un programa, actualizarlo, volver atrás y mirar por dentro.
3. [Dominios](docs/domains.md): direcciones con HTTPS, redes privadas y puertos publicados.
4. [Firewalls y redes](docs/firewall.md): quién puede entrar, y quién habla con quién.
5. [Jobs](docs/jobs.md): lo que se ejecuta hasta el final, cuando se pide o a una hora.
6. [Volúmenes, secrets y configs](docs/volumes-and-secrets.md): los archivos, las contraseñas y los ajustes de los contenedores.
7. [Imágenes](docs/images.md): registries privados, e imágenes creadas en el servidor.
8. [Archivos](docs/files.md): todo en YAML, guardado en Git y aplicado solo.
9. [El comando](docs/command.md): servidores, espacios de trabajo, y salida para scripts.
10. [Personas](docs/people.md): espacios de trabajo, proyectos, roles, límites y claves de API.
11. [API y agentes de IA](docs/api.md): usarlo desde otros programas.
12. [Copias de seguridad](docs/backups.md): hacerlas, guardarlas y restaurarlas.
13. [Actualizar](docs/update.md): una versión nueva, a mano o sola.
14. [Configuración](docs/settings.md): las opciones y dónde están.
15. [Seguridad](docs/safety.md): lo que protege el servidor, y lo que depende de ti.
16. [Problemas](docs/troubleshooting.md): qué quiere decir cada mensaje.
17. [Por dentro](docs/internals.md): cómo funciona.
18. [Desarrollo](docs/development.md): preparar, probar y cambiar el código.

### Licencia

[Apache 2.0](LICENSE), y [NOTICE](NOTICE) dice lo que viene de otros. Para avisar de un problema de seguridad, mira [SECURITY.md](SECURITY.md).
