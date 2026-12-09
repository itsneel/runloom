# Exercise the checked-in workflow gates without contacting GitHub.
require 'json'
require 'minitest/autorun'
require 'open3'
require 'tmpdir'
require 'yaml'

class WorkflowApprovalTest < Minitest::Test
  DIR = File.expand_path('../../.github/workflows', __dir__)
  GATE = './.github/workflows/owner-approval.yml'

  def workflow(file)
    YAML.load_file(File.join(DIR, file))
  end

  def test_every_entry_point_starts_with_owner_approval
    Dir.glob(File.join(DIR, '*.{yml,yaml}')).each do |file|
      next if File.basename(file) == 'owner-approval.yml'
      jobs = workflow(File.basename(file)).fetch('jobs')
      roots = jobs.select { |_, job| Array(job['needs']).empty? }
      assert_equal ['approval'], roots.keys, file
      assert_equal GATE, roots.fetch('approval').fetch('uses'), file
      assert_equal({ 'actions' => 'read' }, roots.fetch('approval').fetch('permissions'), file)
    end
  end

  def test_cleanup_checks_both_initiators_even_on_retry
    jobs = workflow('delete-preview-tags.yml').fetch('jobs')
    %w[approval cleanup].each do |job|
      guard = jobs.fetch(job).fetch('if')
      assert_equal ["github.repository == 'itsneel/runloom'", "github.ref == 'refs/heads/master'",
                    "github.actor_id == '6545006'", "github.triggering_actor == 'itsneel'"], guard.split(' && ')
    end
    assert_equal 'approval', jobs['cleanup']['needs']
    assert_equal({ 'contents' => 'write' }, jobs['cleanup']['permissions'])
    assert_includes jobs['cleanup']['steps'].last['run'], 'make delete-preview-tags'
  end

  def test_gate_verifies_owner_identity_environment_and_protected_ref
    job = workflow('owner-approval.yml').fetch('jobs').fetch('review')
    assert_equal 'release', job.fetch('environment')
    approved = { state: 'approved', user: { id: 6545006 }, environments: [{ name: 'release' }] }
    Dir.mktmpdir do |dir|
      gh = File.join(dir, 'gh')
      File.write(gh, "#!/bin/sh\ntest \"$1 $2\" = 'api repos/example/runloom/actions/runs/1/approvals' || exit 2\nprintf '%s' \"$REVIEWS\"\n")
      File.chmod(0o700, gh)
      check = lambda do |reviews, ref = 'refs/heads/master', protected_ref = 'true'|
        env = { 'PATH' => "#{dir}:#{ENV.fetch('PATH')}", 'REVIEWS' => JSON.generate(reviews),
                'GITHUB_REPOSITORY' => 'example/runloom', 'GITHUB_RUN_ID' => '1',
                'GITHUB_REF' => ref, 'GITHUB_REF_PROTECTED' => protected_ref }
        Open3.capture3(env, 'bash', '-c', job.fetch('steps').first.fetch('run')).last.success?
      end
      assert check.call([approved])
      assert check.call([approved], 'refs/heads/release')
      refute check.call([])
      refute check.call([approved.merge(user: { id: 1 })])
      refute check.call([approved.merge(state: 'rejected')])
      refute check.call([approved.merge(environments: [{ name: 'github-pages' }])])
      refute check.call([approved], 'refs/tags/master')
      refute check.call([approved], 'refs/heads/master', 'false')
    end
  end
end
