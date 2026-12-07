require "sinatra"

set :bind, "0.0.0.0"
set :port, ENV.fetch("PORT", 4567)
set :host_authorization, { permitted_hosts: [] }

get "/" do
  content_type "text/plain"
  "Hello from Ruby #{RUBY_VERSION}\n"
end
