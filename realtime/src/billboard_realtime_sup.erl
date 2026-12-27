-module(billboard_realtime_sup).
-behaviour(supervisor).

-export([start_link/0, init/1]).

start_link() ->
    supervisor:start_link({local, ?MODULE}, ?MODULE, []).

init([]) ->
    SupFlags = #{strategy => one_for_one, intensity => 10, period => 60},
    Children = [
        #{id => bell_ets_store,
          start => {bell_ets_store, start_link, []},
          restart => permanent,
          shutdown => 5000,
          type => worker},
        #{id => bell_ttl_sweeper,
          start => {bell_ttl_sweeper, start_link, []},
          restart => permanent,
          shutdown => 2000,
          type => worker},
        #{id => bell_http_server,
          start => {bell_http_server, start_link, []},
          restart => permanent,
          shutdown => 2000,
          type => worker}
    ],
    {ok, {SupFlags, Children}}.
