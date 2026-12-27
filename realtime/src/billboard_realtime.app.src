{application, billboard_realtime,
 [{description, "Billboard ephemeral Bells & real-time ETS service"},
  {vsn, "0.1.0"},
  {registered, [billboard_realtime_sup, bell_ets_store, bell_ttl_sweeper, bell_http_server]},
  {mod, {billboard_realtime_app, []}},
  {applications, [kernel, stdlib, crypto]},
  {modules, [
      billboard_realtime_app,
      billboard_realtime_sup,
      bell_hmac_auth,
      bell_ets_store,
      bell_ttl_sweeper,
      bell_http_router,
      bell_http_server
  ]}
 ]}.
