// The built-in terms of use and privacy notice of a server, in the three
// locales. They describe what the software does (one session cookie, where
// data goes); who runs the server comes from its settings (legal.operator,
// legal.contact). {operator} and {contact} are filled in when shown.
import type { Locale } from '#lib/i18n/index.svelte.js';

export type Doc = { title: string; updated: string; intro: string; sections: { h: string; p: string[] }[] };
export const LEGAL_VERSION = '2026-12-29';

export const terms: Record<Locale, Doc> = {
	en: {
		title: 'Terms of use',
		updated: 'Version of 29 December 2026',
		intro: 'These terms apply to this server. By creating an account or using it, you agree to them.',
		sections: [
			{ h: 'Who runs this server', p: ['This server runs capibox, open-source software, and is run by {operator}. The authors of the software do not run this server, cannot see what is on it and are not a party to these terms.'] },
			{ h: 'Your account', p: ['Accounts are created by invitation. Keep your password to yourself: what is done with your account is treated as done by you. Tell the operator at once if you think someone else has used it.'] },
			{ h: 'What you may do here', p: ['You may run programs, keep their files and give them addresses, for lawful purposes.', 'You may not use this server to break the law, send messages people did not ask for, attack or probe other systems, reach data of workspaces you do not belong to, or use so much of the server that others cannot work.'] },
			{ h: 'Your content', p: ['What you create and store here stays yours. The operator keeps it only to run the service for you.', 'You answer for the programs and data you bring in, including personal data of other people, and for having the right to use the images, accounts and keys you put here.'] },
			{ h: 'What you run acts in your name', p: ['A container keeps running and a job runs on its schedule without anyone watching: they answer visitors, change data and talk to other systems as you set them up. Test them before leaving them on. You answer for what they do.'] },
			{ h: 'AI agents you connect', p: ['An AI agent you allow to use this server acts as you, and what it reads here goes to the service it runs on. What a model does can be wrong: give it only the access it needs, and look at what it did.'] },
			{ h: 'No warranty', p: ['The service is provided as it is. It can stop, lose data or behave unexpectedly, and to the extent the law allows the operator and the authors of the software are not liable for losses that follow. Keep your own copies of what matters: what you run can be exported as files, and the files of a volume can be downloaded.'] },
			{ h: 'Ending', p: ['You may stop using the server at any time and ask the operator to close your account and delete what you keep here. The operator may close an account that breaks these terms. A closed account can no longer sign in.'] },
			{ h: 'Changes and contact', p: ['The operator may change these terms; the version date above says when. Questions go to {contact}.'] }
		]
	},
	'pt-BR': {
		title: 'Termos de uso',
		updated: 'Versão de 29 de dezembro de 2026',
		intro: 'Estes termos valem para este servidor. Ao criar uma conta ou usá-lo, você concorda com eles.',
		sections: [
			{ h: 'Quem opera este servidor', p: ['Este servidor roda o capibox, um software de código aberto, e é operado por {operator}. Os autores do software não operam este servidor, não têm acesso ao que está nele e não são parte destes termos.'] },
			{ h: 'Sua conta', p: ['As contas são criadas por convite. Não compartilhe sua senha: o que for feito com a sua conta é considerado feito por você. Avise o operador imediatamente se achar que outra pessoa a usou.'] },
			{ h: 'O que você pode fazer aqui', p: ['Você pode rodar programas, guardar os arquivos deles e dar endereços a eles, para fins lícitos.', 'Você não pode usar este servidor para violar a lei, enviar mensagens não solicitadas, atacar ou sondar outros sistemas, acessar dados de workspaces dos quais não faz parte, nem consumir o servidor a ponto de impedir o trabalho dos outros.'] },
			{ h: 'Seu conteúdo', p: ['O que você cria e guarda aqui continua sendo seu. O operador o mantém apenas para prestar o serviço a você.', 'Você responde pelos programas e dados que traz para cá, inclusive dados pessoais de terceiros, e por ter o direito de usar as imagens, contas e chaves que coloca aqui.'] },
			{ h: 'O que você roda age em seu nome', p: ['Um contêiner fica rodando e um job roda na agenda dele sem ninguém olhando: eles respondem a visitantes, alteram dados e falam com outros sistemas conforme você configurou. Teste antes de deixá-los ligados. Você responde pelo que eles fizerem.'] },
			{ h: 'Agentes de IA que você conecta', p: ['Um agente de IA que você autoriza a usar este servidor age como você, e o que ele lê aqui vai para o serviço em que ele roda. O que um modelo faz pode estar errado: dê a ele só o acesso necessário, e confira o que ele fez.'] },
			{ h: 'Sem garantia', p: ['O serviço é oferecido como está. Ele pode parar, perder dados ou se comportar de forma inesperada e, até onde a lei permitir, o operador e os autores do software não respondem pelos prejuízos decorrentes. Guarde suas próprias cópias do que importa: o que você roda pode ser exportado como arquivos, e os arquivos de um volume podem ser baixados.'] },
			{ h: 'Encerramento', p: ['Você pode deixar de usar o servidor a qualquer momento e pedir ao operador que encerre a sua conta e apague o que você guarda aqui. O operador pode encerrar uma conta que descumpra estes termos. Uma conta encerrada não entra mais.'] },
			{ h: 'Mudanças e contato', p: ['O operador pode alterar estes termos; a data da versão acima indica quando. Dúvidas: {contact}.'] }
		]
	},
	es: {
		title: 'Términos de uso',
		updated: 'Versión del 29 de diciembre de 2026',
		intro: 'Estos términos se aplican a este servidor. Al crear una cuenta o usarlo, los aceptas.',
		sections: [
			{ h: 'Quién opera este servidor', p: ['Este servidor ejecuta capibox, un software de código abierto, y lo opera {operator}. Los autores del software no operan este servidor, no pueden ver lo que contiene y no son parte de estos términos.'] },
			{ h: 'Tu cuenta', p: ['Las cuentas se crean por invitación. No compartas tu contraseña: lo que se haga con tu cuenta se considera hecho por ti. Avisa al operador de inmediato si crees que otra persona la ha usado.'] },
			{ h: 'Qué puedes hacer aquí', p: ['Puedes ejecutar programas, guardar sus archivos y darles direcciones, con fines lícitos.', 'No puedes usar este servidor para infringir la ley, enviar mensajes no solicitados, atacar o sondear otros sistemas, acceder a datos de espacios de trabajo a los que no perteneces, ni consumir el servidor hasta impedir el trabajo de los demás.'] },
			{ h: 'Tu contenido', p: ['Lo que creas y guardas aquí sigue siendo tuyo. El operador lo conserva solo para prestarte el servicio.', 'Respondes de los programas y datos que traes, incluidos los datos personales de terceros, y de tener derecho a usar las imágenes, cuentas y claves que pones aquí.'] },
			{ h: 'Lo que ejecutas actúa en tu nombre', p: ['Un contenedor sigue en marcha y un job se ejecuta en su horario sin que nadie los vigile: responden a visitantes, cambian datos y hablan con otros sistemas tal como los configuraste. Pruébalos antes de dejarlos encendidos. Respondes de lo que hagan.'] },
			{ h: 'Agentes de IA que conectas', p: ['Un agente de IA al que autorizas a usar este servidor actúa como tú, y lo que lee aquí va al servicio en el que se ejecuta. Lo que hace un modelo puede ser erróneo: dale solo el acceso que necesita, y revisa lo que hizo.'] },
			{ h: 'Sin garantía', p: ['El servicio se ofrece tal cual. Puede detenerse, perder datos o comportarse de forma inesperada y, en la medida en que la ley lo permita, el operador y los autores del software no responden de las pérdidas que se deriven. Guarda tus propias copias de lo importante: lo que ejecutas se puede exportar como archivos, y los archivos de un volumen se pueden descargar.'] },
			{ h: 'Finalización', p: ['Puedes dejar de usar el servidor en cualquier momento y pedir al operador que cierre tu cuenta y borre lo que guardas aquí. El operador puede cerrar una cuenta que incumpla estos términos. Una cuenta cerrada ya no puede iniciar sesión.'] },
			{ h: 'Cambios y contacto', p: ['El operador puede cambiar estos términos; la fecha de la versión de arriba indica cuándo. Dudas: {contact}.'] }
		]
	}
};

export const privacy: Record<Locale, Doc> = {
	en: {
		title: 'Privacy and cookies',
		updated: 'Version of 29 December 2026',
		intro: 'What this server keeps about you, why, and the one cookie it uses.',
		sections: [
			{ h: 'Who is responsible', p: ['{operator} runs this server and decides how the data on it is used. Requests about your data go to {contact}.'] },
			{ h: 'What is kept', p: ['Your account: name, e-mail address and a scrambled form of your password (the password itself is never stored).', 'What you create: containers, domains, jobs and the rest with their settings, the files of your volumes and what your programs write in their logs. Secrets and registry logins are stored encrypted.', 'A record of activity: who changed what and when, with the network address the request came from, and the runs of each job.', 'The latest visits to the domains served here: the address asked for, the time and the network address of the visitor.'] },
			{ h: 'Why', p: ['To let you sign in, run what you put here, show you what happened and keep the server safe. Nothing is used for advertising and nothing is sold.'] },
			{ h: 'Who else receives data', p: ['The image registries your containers come from, with the login you saved for them, and the certificate authority, with the names of your domains, which certificates make public.', 'The services your own programs talk to, and the AI agents you connect, with what they read in your name.', 'Nobody else, unless the law requires it.'] },
			{ h: 'Cookies', p: ['One cookie, capibox_session, keeps you signed in. It is strictly necessary, cannot be read by scripts, and lasts up to 30 days or until you sign out.', 'Your browser also remembers a few preferences on your device (language, light or dark mode, the side menu, the workspace and project shown). They are not sent anywhere.', 'There are no analytics, advertising or third-party cookies, so there is nothing to accept or refuse.'] },
			{ h: 'How long', p: ['Until you delete it, or the operator does. Closing an account stops it from signing in and keeps its name, its e-mail address and the record of what it did: ask the operator if you want those deleted too. Copies can remain in the server\'s backups until those are replaced.'] },
			{ h: 'Your rights', p: ['You can ask the operator to see, correct, export or delete your data, and to explain how it is used. Data protection laws such as the LGPD and the GDPR give you these rights; you can also complain to your data protection authority.'] }
		]
	},
	'pt-BR': {
		title: 'Privacidade e cookies',
		updated: 'Versão de 29 de dezembro de 2026',
		intro: 'O que este servidor guarda sobre você, por quê, e o único cookie que ele usa.',
		sections: [
			{ h: 'Quem é o responsável', p: ['{operator} opera este servidor e decide como os dados nele são usados (é o controlador). Pedidos sobre os seus dados: {contact}.'] },
			{ h: 'O que é guardado', p: ['Sua conta: nome, e-mail e uma forma embaralhada da sua senha (a senha em si nunca é armazenada).', 'O que você cria: contêineres, domínios, jobs e o resto com as configurações deles, os arquivos dos seus volumes e o que os seus programas escrevem nos logs. Secrets e logins de registry ficam cifrados.', 'Um registro de atividade: quem alterou o quê e quando, com o endereço de rede de onde veio o pedido, e as execuções de cada job.', 'As últimas visitas aos domínios servidos aqui: o endereço pedido, a hora e o endereço de rede do visitante.'] },
			{ h: 'Por quê', p: ['Para você entrar, rodar o que colocou aqui, ver o que aconteceu e manter o servidor seguro. Nada é usado para publicidade e nada é vendido.'] },
			{ h: 'Quem mais recebe dados', p: ['Os registries de onde vêm as imagens dos seus contêineres, com o login que você salvou para eles, e a autoridade certificadora, com os nomes dos seus domínios, que os certificados tornam públicos.', 'Os serviços com que os seus próprios programas conversam, e os agentes de IA que você conecta, com o que eles leem em seu nome.', 'Ninguém mais, salvo exigência legal.'] },
			{ h: 'Cookies', p: ['Um cookie, capibox_session, mantém você conectado. Ele é estritamente necessário, não pode ser lido por scripts e dura até 30 dias ou até você sair.', 'Seu navegador também guarda algumas preferências no seu aparelho (idioma, modo claro ou escuro, o menu lateral, o workspace e o projeto mostrados). Elas não são enviadas a lugar nenhum.', 'Não há cookies de análise, de publicidade nem de terceiros, portanto não há nada para aceitar ou recusar.'] },
			{ h: 'Por quanto tempo', p: ['Até você apagar, ou o operador apagar. Encerrar uma conta impede que ela entre e mantém o nome, o e-mail e o registro do que ela fez: peça ao operador se quiser que isso também seja apagado. Cópias podem permanecer nos backups do servidor até serem substituídas.'] },
			{ h: 'Seus direitos', p: ['Você pode pedir ao operador para ver, corrigir, exportar ou apagar os seus dados, e para explicar como são usados. Leis como a LGPD e o GDPR garantem esses direitos; você também pode reclamar à autoridade de proteção de dados (no Brasil, a ANPD).'] }
		]
	},
	es: {
		title: 'Privacidad y cookies',
		updated: 'Versión del 29 de diciembre de 2026',
		intro: 'Qué guarda este servidor sobre ti, por qué, y la única cookie que usa.',
		sections: [
			{ h: 'Quién es el responsable', p: ['{operator} opera este servidor y decide cómo se usan los datos que contiene. Las solicitudes sobre tus datos: {contact}.'] },
			{ h: 'Qué se guarda', p: ['Tu cuenta: nombre, correo y una forma cifrada irreversible de tu contraseña (la contraseña en sí nunca se almacena).', 'Lo que creas: contenedores, dominios, jobs y lo demás con su configuración, los archivos de tus volúmenes y lo que tus programas escriben en sus registros. Los secrets y los logins de registry se almacenan cifrados.', 'Un registro de actividad: quién cambió qué y cuándo, con la dirección de red desde la que llegó la petición, y las ejecuciones de cada job.', 'Las últimas visitas a los dominios servidos aquí: la dirección pedida, la hora y la dirección de red del visitante.'] },
			{ h: 'Por qué', p: ['Para que puedas iniciar sesión, ejecutar lo que pones aquí, ver lo ocurrido y mantener seguro el servidor. Nada se usa para publicidad y nada se vende.'] },
			{ h: 'Quién más recibe datos', p: ['Los registries de los que vienen las imágenes de tus contenedores, con el login que guardaste para ellos, y la autoridad de certificación, con los nombres de tus dominios, que los certificados hacen públicos.', 'Los servicios con los que hablan tus propios programas, y los agentes de IA que conectas, con lo que leen en tu nombre.', 'Nadie más, salvo que la ley lo exija.'] },
			{ h: 'Cookies', p: ['Una cookie, capibox_session, mantiene tu sesión iniciada. Es estrictamente necesaria, los scripts no pueden leerla y dura hasta 30 días o hasta que cierres sesión.', 'Tu navegador también recuerda algunas preferencias en tu dispositivo (idioma, modo claro u oscuro, el menú lateral, el espacio de trabajo y el proyecto mostrados). No se envían a ningún sitio.', 'No hay cookies de analítica, de publicidad ni de terceros, así que no hay nada que aceptar o rechazar.'] },
			{ h: 'Cuánto tiempo', p: ['Hasta que lo borres tú, o lo borre el operador. Cerrar una cuenta le impide iniciar sesión y conserva el nombre, el correo y el registro de lo que hizo: pide al operador que también lo borre si lo quieres. Pueden quedar copias en las copias de seguridad del servidor hasta que se reemplacen.'] },
			{ h: 'Tus derechos', p: ['Puedes pedir al operador ver, corregir, exportar o eliminar tus datos, y que te explique cómo se usan. Leyes como el RGPD y la LGPD te dan estos derechos; también puedes reclamar ante tu autoridad de protección de datos.'] }
		]
	}
};
