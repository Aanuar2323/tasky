import express, { Router } from 'express';
import { crearVerificadorSupabase, exigirSesion } from './sesion.js';
import { crearRouterDescargaLaboratorio } from './descarga.js';

const idValido = /^[A-Za-z0-9_-]{1,64}$/;

export function crearEspacioLaboratorio(configuracion, obtenerBytes) {
  const origen = new URL(configuracion.urlProyecto);
  if (origen.protocol !== 'https:' || origen.username || origen.password ||
      origen.pathname !== '/' || origen.search || origen.hash ||
      !/^sb_publishable_[A-Za-z0-9_-]+$/.test(configuracion.clavePublicable)) {
    throw new Error('Configuración de espacio inválida');
  }
  const fetchImpl = configuracion.fetchImpl ?? fetch;
  const router = Router();

  router.use((req, res, next) => {
    res.set('Cache-Control', 'private, no-store');
    next();
  });
  router.use('/descarga', crearRouterDescargaLaboratorio(configuracion, obtenerBytes));
  router.use(exigirSesion(crearVerificadorSupabase(configuracion)));

  async function rpc(nombre, parametros, authorization) {
    const respuesta = await fetchImpl(new URL('/rest/v1/rpc/' + nombre, origen), {
      method: 'POST',
      redirect: 'error',
      signal: AbortSignal.timeout(5000),
      headers: {
        authorization, apikey: configuracion.clavePublicable,
        'Content-Profile': 'public', 'Content-Type': 'application/json',
      },
      body: JSON.stringify(parametros),
    });
    if (respuesta.status === 401) return { status: 401 };
    if (respuesta.status === 403) {
      const error = await respuesta.json().catch(() => null);
      return { status: error?.code === 'PGRST301' ? 401 : 404 };
    }
    if (respuesta.status === 400) {
      const error = await respuesta.json().catch(() => null);
      if (error?.code === 'P0001') return { status: 404 };
      if (error?.code === '22023') return { status: 400 };
    }
    if (!respuesta.ok) throw new Error('Proveedor no disponible');
    return { datos: await respuesta.json() };
  }

  const base = '/:org/proyectos/:proyecto/areas/:area';
  const rutas = [
    { ruta: '/:org/catalogo', nombre: 'catalogoCompartido', tipo: 'catalogo' },
    { ruta: base + '/chats', nombre: 'listarChatsV2', tipo: 'chats' },
    { ruta: base + '/chats/:chat', nombre: 'leerChatV2', tipo: 'chat' },
    { ruta: base + '/chats/:chat/mensajes', nombre: 'mensajesChatV2', tipo: 'mensajes' },
    { ruta: base + '/reglas', nombre: 'listarreglasArea', tipo: 'reglas' },
    { ruta: base + '/contexto', nombre: 'listarcontextoArea', tipo: 'contexto' },
  ];

  for (const { ruta, nombre, tipo } of rutas) {
    router.get(ruta, async (req, res) => {
      const { org, proyecto, area, chat } = req.params;
      if (!/^[1-9][0-9]*$/.test(org) || Number(org) > 2147483647 ||
          [proyecto, area, chat].some(valor => valor !== undefined && !idValido.test(valor))) {
        return res.sendStatus(400);
      }
      const parametros = { org: Number(org) };
      if (proyecto !== undefined) Object.assign(parametros, { proyecto, area });
      if (chat !== undefined) parametros.chat = chat;
      if (tipo === 'chats' || tipo === 'mensajes') {
        const limite = req.query.limite ?? '50';
        const despues = req.query.despues ?? (tipo === 'chats' ? '' : '-1');
        if (typeof limite !== 'string' || !/^[1-9][0-9]{0,2}$/.test(limite) ||
            Number(limite) > 100 || typeof despues !== 'string' ||
            (tipo === 'chats' ? (despues !== '' && !idValido.test(despues)) :
              !/^(?:-1|0|[1-9][0-9]{0,14})$/.test(despues))) {
          return res.sendStatus(400);
        }
        Object.assign(parametros, { limite: Number(limite), despues: tipo === 'mensajes' ? Number(despues) : despues });
      }
      try {
        const resultado = await rpc(nombre, parametros, req.get('authorization'));
        if (resultado.status) return res.sendStatus(resultado.status);
        if (!Array.isArray(resultado.datos)) throw new Error('Respuesta inválida');
        if (tipo === 'chat' && resultado.datos.length !== 1) return res.sendStatus(404);
        const campos = {
          chats: ['ID_chat', 'DS_nombre'],
          chat: ['ID_chat', 'DS_nombre'],
          mensajes: ['ID_mensaje', 'NU_orden', 'CD_rol', 'DS_contenido'],
          reglas: ['ID_regla', 'DS_nombre', 'DS_contenido', 'NU_orden'],
          contexto: ['ID_contexto', 'DS_nombre', 'DS_contenido', 'NU_orden'],
        };
        if (tipo === 'catalogo') {
          return res.json(resultado.datos.map(p => ({
            id: p.id, nombre: p.nombre,
            areas: Array.isArray(p.areas) ? p.areas.map(a => ({ id: a.id, nombre: a.nombre, orden: a.orden })) : [],
          })));
        }
        const filas = resultado.datos.map(fila =>
          Object.fromEntries(campos[tipo].filter(campo => Object.hasOwn(fila, campo)).map(campo => [campo, fila[campo]]))
        );
        return res.json(tipo === 'chat' ? filas[0] : filas);
      } catch {
        return res.sendStatus(503);
      }
    });
  }
  const escrituras = [
    { ruta: '/:org/proyectos', nombre: 'crearProyectoV2', campo: 'nombre' },
    { ruta: '/:org/proyectos/:proyecto/areas', nombre: 'crearAreaV2', campo: 'nombre' },
    { ruta: base + '/chats/:chat/mensajes', nombre: 'anexarMensajeUsuarioV2', campo: 'contenido' },
  ];
  for (const { ruta, nombre, campo } of escrituras) {
    router.post(ruta, express.json({ limit: '70kb' }), async (req, res) => {
      const { org, proyecto, area, chat } = req.params;
      const valor = req.body?.[campo];
      if (!/^[1-9][0-9]*$/.test(org) || Number(org) > 2147483647 ||
          [proyecto, area, chat].some(id => id !== undefined && !idValido.test(id)) ||
          typeof valor !== 'string' || !valor.trim() ||
          (campo === 'nombre' ? Array.from(valor.trim()).length > 120 : Buffer.byteLength(valor) > 65536)) {
        return res.sendStatus(400);
      }
      const parametros = { org: Number(org), [campo]: campo === 'nombre' ? valor.trim() : valor };
      if (proyecto !== undefined) parametros.proyecto = proyecto;
      if (area !== undefined) parametros.area = area;
      if (chat !== undefined) parametros.chat = chat;
      try {
        const resultado = await rpc(nombre, parametros, req.get('authorization'));
        if (resultado.status) return res.sendStatus(resultado.status);
        if (campo === 'nombre') {
          if (typeof resultado.datos !== 'string' || !idValido.test(resultado.datos)) throw new Error('Respuesta inválida');
          return res.status(201).json({ id: resultado.datos });
        }
        const filas = resultado.datos;
        if (!Array.isArray(filas) || filas.length !== 1 || typeof filas[0].ID_mensaje !== 'string' ||
            !idValido.test(filas[0].ID_mensaje) || !Number.isSafeInteger(filas[0].NU_orden) || filas[0].NU_orden < 0) {
          throw new Error('Respuesta inválida');
        }
        return res.status(201).json({ ID_mensaje: filas[0].ID_mensaje, NU_orden: filas[0].NU_orden });
      } catch {
        return res.sendStatus(503);
      }
    });
  }
  return router;
}

// Sin rutas legado ni configuración de escucha de producción.
export function crearAppEspacioLaboratorio(configuracion, obtenerBytes) {
  const app = express();
  app.disable('x-powered-by');
  app.use('/laboratorio/espacio', crearEspacioLaboratorio(configuracion, obtenerBytes));
  return app;
}
