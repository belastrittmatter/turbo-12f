Feature: scene

  Scenario: The 3D scene draws one still frame for a reduced-motion browser
    When a visitor opens the home page
    Then the scene has drawn its first frame
    And the scene is paused

  Scenario: A visitor can play and pause the scene
    When a visitor opens the home page
    And the visitor presses "Play"
    Then the scene is playing
    When the visitor presses "Pause"
    Then the scene is paused
