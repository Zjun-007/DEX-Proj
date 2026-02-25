-- WARNING: This schema is for context only and is not meant to be run.
-- Table order and constraints may not be valid for execution.

CREATE TABLE public.liquidity_events (
  transaction_hash text NOT NULL,
  log_index integer NOT NULL,
  pool_address text,
  type text NOT NULL,
  owner text NOT NULL,
  amount numeric NOT NULL,
  amount0 numeric NOT NULL,
  amount1 numeric NOT NULL,
  tick_lower integer,
  tick_upper integer,
  block_number numeric NOT NULL,
  block_timestamp timestamp with time zone NOT NULL,
  created_at timestamp with time zone DEFAULT now(),
  CONSTRAINT liquidity_events_pkey PRIMARY KEY (transaction_hash, log_index),
  CONSTRAINT liquidity_events_pool_address_fkey FOREIGN KEY (pool_address) REFERENCES public.pools(address)
);
CREATE TABLE public.pools (
  address text NOT NULL,
  token0 text,
  token1 text,
  fee integer NOT NULL,
  tick_lower integer NOT NULL,
  tick_upper integer NOT NULL,
  liquidity numeric DEFAULT 0,
  sqrt_price_x96 numeric DEFAULT 0,
  tick integer DEFAULT 0,
  created_at timestamp with time zone DEFAULT now(),
  CONSTRAINT pools_pkey PRIMARY KEY (address),
  CONSTRAINT pools_token0_fkey FOREIGN KEY (token0) REFERENCES public.tokens(address),
  CONSTRAINT pools_token1_fkey FOREIGN KEY (token1) REFERENCES public.tokens(address)
);
CREATE TABLE public.positions (
  id numeric NOT NULL,
  owner text NOT NULL,
  pool_address text,
  token0 text,
  token1 text,
  tick_lower integer NOT NULL,
  tick_upper integer NOT NULL,
  liquidity numeric DEFAULT 0,
  fee_growth_inside0_last_x128 numeric DEFAULT 0,
  fee_growth_inside1_last_x128 numeric DEFAULT 0,
  tokens_owed0 numeric DEFAULT 0,
  tokens_owed1 numeric DEFAULT 0,
  created_at timestamp with time zone DEFAULT now(),
  updated_at timestamp with time zone DEFAULT now(),
  CONSTRAINT positions_pkey PRIMARY KEY (id),
  CONSTRAINT positions_pool_address_fkey FOREIGN KEY (pool_address) REFERENCES public.pools(address),
  CONSTRAINT positions_token0_fkey FOREIGN KEY (token0) REFERENCES public.tokens(address),
  CONSTRAINT positions_token1_fkey FOREIGN KEY (token1) REFERENCES public.tokens(address)
);
CREATE TABLE public.swaps (
  transaction_hash text NOT NULL,
  log_index integer NOT NULL,
  pool_address text,
  sender text NOT NULL,
  recipient text NOT NULL,
  amount0 numeric NOT NULL,
  amount1 numeric NOT NULL,
  sqrt_price_x96 numeric NOT NULL,
  liquidity numeric NOT NULL,
  tick integer NOT NULL,
  block_number numeric NOT NULL,
  block_timestamp timestamp with time zone NOT NULL,
  created_at timestamp with time zone DEFAULT now(),
  CONSTRAINT swaps_pkey PRIMARY KEY (transaction_hash, log_index),
  CONSTRAINT swaps_pool_address_fkey FOREIGN KEY (pool_address) REFERENCES public.pools(address)
);
CREATE TABLE public.ticks (
  pool_address text NOT NULL,
  tick_index integer NOT NULL,
  liquidity_gross numeric DEFAULT 0,
  liquidity_net numeric DEFAULT 0,
  fee_growth_outside0_x128 numeric DEFAULT 0,
  fee_growth_outside1_x128 numeric DEFAULT 0,
  created_at timestamp with time zone DEFAULT now(),
  updated_at timestamp with time zone DEFAULT now(),
  CONSTRAINT ticks_pkey PRIMARY KEY (pool_address, tick_index),
  CONSTRAINT ticks_pool_address_fkey FOREIGN KEY (pool_address) REFERENCES public.pools(address)
);
CREATE TABLE public.tokens (
  address text NOT NULL,
  symbol text,
  name text,
  decimals integer,
  created_at timestamp with time zone DEFAULT now(),
  CONSTRAINT tokens_pkey PRIMARY KEY (address)
);