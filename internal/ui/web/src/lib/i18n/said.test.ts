// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { said } from './said';

describe('messages of the server', () => {
	test('are shown in the language of the person', () => {
		expect(said('wrong e-mail or password', '', 'pt-BR')).toBe('E-mail ou senha incorretos');
		expect(said('wrong e-mail or password', '', 'es')).toBe('Correo o contraseña incorrectos');
		expect(said('email: another account has this e-mail', 'email', 'en')).toBe('Another account has this e-mail');
	});
	test('lose the name of the field in front, and say which one is empty', () => {
		expect(said('email: another account has this e-mail', 'email', 'pt-BR')).toBe('Já existe uma conta com este e-mail');
		expect(said('name: required', 'name', 'pt-BR')).toBe('Preencha o campo Nome');
		expect(said('name: required', 'name', 'en')).toBe('Fill in the field Name');
	});
	test('keep what the server wrote in them', () => {
		expect(said('ports: port 80 is listed twice', 'ports', 'pt-BR')).toBe('A porta 80 aparece duas vezes');
		expect(said('ports: port 80 is listed twice', 'ports', 'en')).toBe('Port 80 is listed twice');
		expect(said('to: there is no container named "shop" in this workspace; make it first, or leave to empty and set it later', 'to', 'es')).toBe(
			'No existe un contenedor llamado shop en este espacio de trabajo. Crea el contenedor antes, o deja el destino vacío y elígelo después'
		);
	});
	test('are not taken for a shorter one that begins the same', () => {
		expect(said('there is no volume "photos"', '', 'pt-BR')).toBe('Não existe um volume chamado photos');
		expect(said('volumes: there is no volume "photos"; create it first (capibox volume create photos)', 'volumes', 'pt-BR')).toBe(
			'Não existe um volume chamado photos. Crie o volume antes (capibox volume create photos)'
		);
		expect(said('there is no container "shop" in this workspace', '', 'pt-BR')).toBe('Não existe o contêiner shop neste workspace');
	});
	test('stay in English when nobody translated them', () => {
		expect(said('the moon is full', undefined, 'pt-BR')).toBe('the moon is full');
		expect(said('signal: say which signal: SIGHUP, HUP or 1', 'signal', 'pt-BR')).toBe('signal: say which signal: SIGHUP, HUP or 1');
	});
});
