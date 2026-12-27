-module(bell_ets_store).
-behaviour(gen_server).

-export([
    start_link/0,
    create_bell/1,
    list_user_bells/1,
    get_unread_count/1,
    accept_bell/2,
    reply_bell/2,
    expire_status_bells/1,
    sweep_expired/0,
    stats/0,
    now_ms/0
]).
-export([init/1, handle_call/3, handle_cast/2, handle_info/2, terminate/2]).

-define(TAB_BY_ID, bells_by_id).
-define(TAB_INBOX, bells_by_inbox).
-define(TAB_OUTBOX, bells_by_outbox).
-define(TAB_STATUS, bells_by_status).
-define(DETS_NAME, bells_snapshot_dets).
-define(DAY_MS, 86400000).

start_link() ->
    gen_server:start_link({local, ?MODULE}, ?MODULE, [], []).

create_bell(BellInput) when is_map(BellInput) ->
    gen_server:call(?MODULE, {create_bell, BellInput}).

list_user_bells(UserId) when is_binary(UserId) ->
    gen_server:call(?MODULE, {list_user_bells, UserId}).

get_unread_count(UserId) when is_binary(UserId) ->
    gen_server:call(?MODULE, {get_unread_count, UserId}).

accept_bell(BellId, ActorUserId) when is_binary(BellId), is_binary(ActorUserId) ->
    gen_server:call(?MODULE, {accept_bell, BellId, ActorUserId}).

reply_bell(BellId, ReplyInput) when is_binary(BellId), is_map(ReplyInput) ->
    gen_server:call(?MODULE, {reply_bell, BellId, ReplyInput}).

expire_status_bells(StatusId) when is_binary(StatusId) ->
    gen_server:call(?MODULE, {expire_status_bells, StatusId}).

sweep_expired() ->
    gen_server:call(?MODULE, sweep_expired).

stats() ->
    gen_server:call(?MODULE, stats).

now_ms() ->
    erlang:system_time(millisecond).

init([]) ->
    ets:new(?TAB_BY_ID, [set, named_table, protected, {read_concurrency, true}]),
    ets:new(?TAB_INBOX, [bag, named_table, protected, {read_concurrency, true}]),
    ets:new(?TAB_OUTBOX, [bag, named_table, protected, {read_concurrency, true}]),
    ets:new(?TAB_STATUS, [bag, named_table, protected, {read_concurrency, true}]),
    DetsEnabled = open_dets_and_restore(),
    {ok, #{dets_enabled => DetsEnabled}}.

handle_call({create_bell, Input}, _From, State) ->
    Now = now_ms(),
    Bell = build_bell_record(Input, Now),
    insert_bell(Bell, maps:get(dets_enabled, State)),
    {reply, {ok, Bell}, State};

handle_call({list_user_bells, UserId}, _From, State) ->
    Now = now_ms(),
    DetsEnabled = maps:get(dets_enabled, State),
    InIds = [Id || {_, Id} <- ets:lookup(?TAB_INBOX, UserId)],
    OutIds = [Id || {_, Id} <- ets:lookup(?TAB_OUTBOX, UserId)],
    UniqueIds = lists:usort(InIds ++ OutIds),
    Active = lists:filtermap(
        fun(Id) ->
            case ets:lookup(?TAB_BY_ID, Id) of
                [{_, Bell}] ->
                    case is_expired(Bell, Now) of
                        true ->
                            delete_bell(Id, DetsEnabled),
                            false;
                        false ->
                            {true, annotate_for_viewer(Bell, UserId)}
                    end;
                [] ->
                    false
            end
        end,
        UniqueIds
    ),
    Sorted = lists:sort(
        fun(A, B) -> maps:get(<<"created_at_ms">>, A, 0) >= maps:get(<<"created_at_ms">>, B, 0) end,
        Active
    ),
    {reply, {ok, Sorted}, State};

handle_call({get_unread_count, UserId}, _From, State) ->
    Now = now_ms(),
    DetsEnabled = maps:get(dets_enabled, State),
    InIds = lists:usort([Id || {_, Id} <- ets:lookup(?TAB_INBOX, UserId)]),
    Count = lists:foldl(
        fun(Id, Acc) ->
            case ets:lookup(?TAB_BY_ID, Id) of
                [{_, Bell}] ->
                    case is_expired(Bell, Now) of
                        true ->
                            delete_bell(Id, DetsEnabled),
                            Acc;
                        false ->
                            case maps:get(<<"response_state">>, Bell, <<"pending">>) of
                                <<"pending">> -> Acc + 1;
                                _ -> Acc
                            end
                    end;
                [] ->
                    Acc
            end
        end,
        0,
        InIds
    ),
    {reply, {ok, Count}, State};

handle_call({accept_bell, BellId, ActorUserId}, _From, State) ->
    DetsEnabled = maps:get(dets_enabled, State),
    case ets:lookup(?TAB_BY_ID, BellId) of
        [] ->
            {reply, {error, not_found}, State};
        [{_, Original}] ->
            Now = now_ms(),
            case is_expired(Original, Now) of
                true ->
                    delete_bell(BellId, DetsEnabled),
                    {reply, {error, expired}, State};
                false ->
                    RecipientId = maps:get(<<"recipient_id">>, Original, <<>>),
                    SenderId = maps:get(<<"sender_id">>, Original, <<>>),
                    case ActorUserId =:= RecipientId of
                        false ->
                            {reply, {error, forbidden}, State};
                        true ->
                            UpdatedOrig = Original#{<<"response_state">> => <<"accepted">>},
                            upsert_bell_record(UpdatedOrig, DetsEnabled),
                            ConfirmId = generate_uuid(),
                            Confirm = #{
                                <<"id">> => ConfirmId,
                                <<"sender_id">> => ActorUserId,
                                <<"recipient_id">> => SenderId,
                                <<"sender_name">> => maps:get(<<"recipient_name">>, Original, <<>>),
                                <<"sender_handle">> => maps:get(<<"recipient_handle">>, Original, <<>>),
                                <<"sender_avatar_url">> => maps:get(<<"recipient_avatar_url">>, Original, <<>>),
                                <<"recipient_name">> => maps:get(<<"sender_name">>, Original, <<>>),
                                <<"recipient_handle">> => maps:get(<<"sender_handle">>, Original, <<>>),
                                <<"recipient_avatar_url">> => maps:get(<<"sender_avatar_url">>, Original, <<>>),
                                <<"kind">> => <<"accepted_response">>,
                                <<"target_id">> => maps:get(<<"target_id">>, Original, <<"WHATSAPP">>),
                                <<"payload_value">> => maps:get(<<"payload_value">>, Original, <<>>),
                                <<"note">> => <<"Accepted your request">>,
                                <<"parent_bell_id">> => BellId,
                                <<"response_state">> => <<"accepted">>,
                                <<"linked_status_id">> => maps:get(<<"linked_status_id">>, Original, null),
                                <<"linked_status_caption">> => maps:get(<<"linked_status_caption">>, Original, null),
                                <<"linked_status_thumb_url">> => maps:get(<<"linked_status_thumb_url">>, Original, null),
                                <<"linked_status_expires_at_ms">> => maps:get(<<"linked_status_expires_at_ms">>, Original, null),
                                <<"created_at_ms">> => Now,
                                <<"expires_at_ms">> => Now + ?DAY_MS
                            },
                            insert_bell(Confirm, DetsEnabled),
                            {reply, {ok, UpdatedOrig, Confirm}, State}
                    end
            end
    end;

handle_call({reply_bell, BellId, ReplyInput}, _From, State) ->
    DetsEnabled = maps:get(dets_enabled, State),
    case ets:lookup(?TAB_BY_ID, BellId) of
        [] ->
            {reply, {error, not_found}, State};
        [{_, Original}] ->
            Now = now_ms(),
            case is_expired(Original, Now) of
                true ->
                    delete_bell(BellId, DetsEnabled),
                    {reply, {error, expired}, State};
                false ->
                    UpdatedOrig = Original#{<<"response_state">> => <<"replied">>},
                    upsert_bell_record(UpdatedOrig, DetsEnabled),
                    Child = build_bell_record(ReplyInput#{<<"parent_bell_id">> => BellId}, Now),
                    insert_bell(Child, DetsEnabled),
                    {reply, {ok, UpdatedOrig, Child}, State}
            end
    end;

handle_call({expire_status_bells, StatusId}, _From, State) ->
    DetsEnabled = maps:get(dets_enabled, State),
    Ids = lists:usort([Id || {_, Id} <- ets:lookup(?TAB_STATUS, StatusId)]),
    lists:foreach(fun(Id) -> delete_bell(Id, DetsEnabled) end, Ids),
    {reply, {ok, length(Ids)}, State};

handle_call(sweep_expired, _From, State) ->
    Now = now_ms(),
    DetsEnabled = maps:get(dets_enabled, State),
    ExpiredIds = ets:foldl(
        fun({Id, Bell}, Acc) ->
            case is_expired(Bell, Now) of
                true -> [Id | Acc];
                false -> Acc
            end
        end,
        [],
        ?TAB_BY_ID
    ),
    lists:foreach(fun(Id) -> delete_bell(Id, DetsEnabled) end, ExpiredIds),
    {reply, {ok, length(ExpiredIds)}, State};

handle_call(stats, _From, State) ->
    Active = ets:info(?TAB_BY_ID, size),
    {reply, #{<<"active_bells">> => Active, <<"dets_enabled">> => maps:get(dets_enabled, State)}, State};

handle_call(_Req, _From, State) ->
    {reply, {error, unknown_call}, State}.

handle_cast(_Msg, State) -> {noreply, State}.
handle_info(_Info, State) -> {noreply, State}.

terminate(_Reason, State) ->
    case maps:get(dets_enabled, State, false) of
        true -> dets:close(?DETS_NAME);
        false -> ok
    end.

%% Internal helpers

build_bell_record(Input, Now) ->
    Id = case maps:get(<<"id">>, Input, <<>>) of
        <<>> -> generate_uuid();
        ExistingId -> ExistingId
    end,
    LinkedExp = maps:get(<<"linked_status_expires_at_ms">>, Input, null),
    DefaultExp = Now + ?DAY_MS,
    ExpiresAt = case LinkedExp of
        N when is_integer(N), N > 0 -> erlang:min(N, DefaultExp);
        _ -> DefaultExp
    end,
    #{
        <<"id">> => Id,
        <<"sender_id">> => maps:get(<<"sender_id">>, Input, <<>>),
        <<"recipient_id">> => maps:get(<<"recipient_id">>, Input, <<>>),
        <<"sender_name">> => maps:get(<<"sender_name">>, Input, <<>>),
        <<"sender_handle">> => maps:get(<<"sender_handle">>, Input, <<>>),
        <<"sender_avatar_url">> => maps:get(<<"sender_avatar_url">>, Input, <<>>),
        <<"recipient_name">> => maps:get(<<"recipient_name">>, Input, <<>>),
        <<"recipient_handle">> => maps:get(<<"recipient_handle">>, Input, <<>>),
        <<"recipient_avatar_url">> => maps:get(<<"recipient_avatar_url">>, Input, <<>>),
        <<"kind">> => maps:get(<<"kind">>, Input, <<"request">>),
        <<"target_id">> => maps:get(<<"target_id">>, Input, <<"WHATSAPP">>),
        <<"payload_value">> => maps:get(<<"payload_value">>, Input, <<>>),
        <<"note">> => maps:get(<<"note">>, Input, <<>>),
        <<"parent_bell_id">> => maps:get(<<"parent_bell_id">>, Input, null),
        <<"response_state">> => maps:get(<<"response_state">>, Input, <<"pending">>),
        <<"linked_status_id">> => maps:get(<<"linked_status_id">>, Input, null),
        <<"linked_status_caption">> => maps:get(<<"linked_status_caption">>, Input, null),
        <<"linked_status_thumb_url">> => maps:get(<<"linked_status_thumb_url">>, Input, null),
        <<"linked_status_expires_at_ms">> => LinkedExp,
        <<"created_at_ms">> => Now,
        <<"expires_at_ms">> => ExpiresAt
    }.

insert_bell(Bell, DetsEnabled) ->
    Id = maps:get(<<"id">>, Bell),
    SenderId = maps:get(<<"sender_id">>, Bell, <<>>),
    RecipientId = maps:get(<<"recipient_id">>, Bell, <<>>),
    StatusId = maps:get(<<"linked_status_id">>, Bell, null),
    ets:insert(?TAB_BY_ID, {Id, Bell}),
    if SenderId =/= <<>> -> ets:insert(?TAB_OUTBOX, {SenderId, Id}); true -> ok end,
    if RecipientId =/= <<>> -> ets:insert(?TAB_INBOX, {RecipientId, Id}); true -> ok end,
    case StatusId of
        S when is_binary(S), S =/= <<>> -> ets:insert(?TAB_STATUS, {S, Id});
        _ -> ok
    end,
    if DetsEnabled -> dets:insert(?DETS_NAME, {Id, Bell}); true -> ok end.

upsert_bell_record(Bell, DetsEnabled) ->
    Id = maps:get(<<"id">>, Bell),
    ets:insert(?TAB_BY_ID, {Id, Bell}),
    if DetsEnabled -> dets:insert(?DETS_NAME, {Id, Bell}); true -> ok end.

delete_bell(Id, DetsEnabled) ->
    case ets:lookup(?TAB_BY_ID, Id) of
        [{_, Bell}] ->
            SenderId = maps:get(<<"sender_id">>, Bell, <<>>),
            RecipientId = maps:get(<<"recipient_id">>, Bell, <<>>),
            StatusId = maps:get(<<"linked_status_id">>, Bell, null),
            ets:delete(?TAB_BY_ID, Id),
            if SenderId =/= <<>> -> ets:delete_object(?TAB_OUTBOX, {SenderId, Id}); true -> ok end,
            if RecipientId =/= <<>> -> ets:delete_object(?TAB_INBOX, {RecipientId, Id}); true -> ok end,
            case StatusId of
                S when is_binary(S), S =/= <<>> -> ets:delete_object(?TAB_STATUS, {S, Id});
                _ -> ok
            end;
        [] ->
            ok
    end,
    if DetsEnabled -> dets:delete(?DETS_NAME, Id); true -> ok end.

is_expired(Bell, Now) ->
    LinkedExp = maps:get(<<"linked_status_expires_at_ms">>, Bell, null),
    Exp = maps:get(<<"expires_at_ms">>, Bell, 0),
    (is_integer(LinkedExp) andalso LinkedExp > 0 andalso Now >= LinkedExp) orelse (Now >= Exp).

annotate_for_viewer(Bell, ViewerId) ->
    IsReceived = maps:get(<<"recipient_id">>, Bell, <<>>) =:= ViewerId,
    Bell#{<<"is_received">> => IsReceived}.

open_dets_and_restore() ->
    case os:getenv("BELL_DETS_PATH") of
        false -> false;
        "" -> false;
        Path ->
            ok = filelib:ensure_dir(Path),
            case dets:open_file(?DETS_NAME, [{file, Path}, {type, set}, {auto_save, 15000}]) of
                {ok, _} ->
                    Now = now_ms(),
                    dets:foldl(
                        fun({Id, Bell}, ok) ->
                            case is_expired(Bell, Now) of
                                true -> dets:delete(?DETS_NAME, Id);
                                false -> insert_bell(Bell, false)
                            end,
                            ok
                        end,
                        ok,
                        ?DETS_NAME
                    ),
                    true;
                _ ->
                    false
            end
    end.

generate_uuid() ->
    Bytes = crypto:strong_rand_bytes(16),
    Hex = binary:encode_hex(Bytes, lowercase),
    <<A:8/binary, B:4/binary, C:4/binary, D:4/binary, E:12/binary>> = Hex,
    <<A/binary, "-", B/binary, "-", C/binary, "-", D/binary, "-", E/binary>>.
