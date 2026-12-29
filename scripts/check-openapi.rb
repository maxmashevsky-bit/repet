#!/usr/bin/env ruby
require "json"
require "open3"
require "yaml"

ROOT = File.expand_path("..", __dir__)
CONTRACTS = File.join(ROOT, "packages/contracts/openapi")
METHODS = %w[delete get head options patch post put trace].freeze

def route_key(method, path)
  [method.upcase, path.gsub(/\{[^\/]+\}/, "{}")]
end

def resolve(documents, file, reference)
  path, pointer = reference.split("#", 2)
  target = path.nil? || path.empty? ? file : File.expand_path(path, File.dirname(file))
  value = documents[target]
  if value.nil? && target.start_with?(ROOT + File::SEPARATOR) && File.extname(target) == ".json"
    value = JSON.parse(File.read(target))
  end
  raise KeyError, "Undocumented target: #{target}" if value.nil?
  if pointer && !pointer.empty?
    raise KeyError, "Not a JSON pointer: #{reference}" unless pointer.start_with?("/")
    pointer.delete_prefix("/").split("/", -1).each do |segment|
      name = segment.gsub("~1", "/").gsub("~0", "~")
      value = value.fetch(value.is_a?(Array) ? Integer(name, 10) : name)
    end
  end
  [target, value]
rescue KeyError, IndexError, ArgumentError, Errno::ENOENT, JSON::ParserError => error
  abort "#{File.basename(file)}: invalid reference #{reference.inspect}: #{error.message}"
end

def verify_references(documents, file, value)
  case value
  when Hash
    resolve(documents, file, value.fetch("$ref")) if value.key?("$ref")
    value.each_value { |child| verify_references(documents, file, child) }
  when Array
    value.each { |child| verify_references(documents, file, child) }
  end
end

routes, status = Open3.capture2("go", "run", "./cmd/access-routes", chdir: File.join(ROOT, "services/core"))
abort "Cannot enumerate HTTP routes" unless status.success?
expected = {}
routes.each_line do |line|
  surface, method, path = line.chomp.split("\t")
  next unless (surface == "core" && path.start_with?("/api/v1/")) ||
              (surface == "bot-internal" && path.start_with?("/api/v1/internal/"))

  expected[route_key(method, path)] = [surface, method, path].join("\t")
end

documents = Dir.glob(File.join(CONTRACTS, "*.yaml")).to_h do |file|
  [file, YAML.safe_load(File.read(file), aliases: true)]
end
operations = {}
errors = []
documents.each do |file, document|
  verify_references(documents, file, document)
  document.fetch("paths").each do |path, item|
    target = file
    target, item = resolve(documents, file, item.fetch("$ref")) if item.key?("$ref")
    full_path = path.start_with?("/api/v1/") ? path : "/api/v1" + path
    item.each do |method, operation|
      next unless METHODS.include?(method)
      path_names = full_path.scan(/\{([^\/]+)\}/).flatten.sort
      declared = (item.fetch("parameters", []) + operation.fetch("parameters", [])).map do |parameter|
        parameter.key?("$ref") ? resolve(documents, target, parameter.fetch("$ref")).last : parameter
      end
      bad_names = declared.select { |parameter| parameter["in"] == "path" }.map { |parameter| parameter.fetch("name") } - path_names
      missing_parameters = path_names - declared.select { |parameter| parameter["in"] == "path" && parameter["required"] == true }.map { |parameter| parameter.fetch("name") }
      errors << "#{File.basename(target)} #{method.upcase} #{full_path}: missing parameters #{missing_parameters.join(',')}" unless missing_parameters.empty?

      errors << "#{method.upcase} #{full_path}: undeclared template parameters #{bad_names.join(', ')}" unless bad_names.empty?
      key = route_key(method, full_path)
      if operations.key?(key) && operations.fetch(key).last != operation
        errors << "Conflicting definitions for #{method.upcase} #{full_path}"
      end
      operations[key] = [target, operation]
    end
  end
end

missing = expected.keys - operations.keys
extra = operations.keys - expected.keys
missing.map { |key| expected.fetch(key) }.sort.each { |row| errors << "Missing operation: #{row}" }
extra.sort.each { |method, path| errors << "No registered route: #{method} #{path}" }
abort errors.join("\n") unless errors.empty?

web = expected.values.count { |record| record.start_with?("core\t") }
puts "OpenAPI: #{web} web operations, #{operations.length - web} private operations, no omitted routes"
